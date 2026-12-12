// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/types"
	"github.com/expr-lang/expr/vm"
	"github.com/miekg/dns"
)

// Names of the variables every expression can use (ADR 0011, "Expressions"). The instance
// variables are also available by their own names.
const (
	VarInput    = "input"    // the start variables
	VarVars     = "vars"     // all instance variables
	VarResult   = "result"   // the result of the action, in output mappings only
	VarContext  = "context"  // the page context of a UI slot
	VarStarter  = "starter"  // the user who started the instance
	VarInstance = "instance" // ID and start time of the instance
)

var reservedVars = []string{VarInput, VarVars, VarResult, VarContext, VarStarter, VarInstance}

// Limits of expressions.
const (
	maxExprNodes = 1000
	// memoryBudget limits what one evaluation may allocate (in expr's units).
	memoryBudget = 1e6
)

// varPattern is the pattern of instance variable names.
var varPattern = regexp.MustCompile(`^[a-z][A-Za-z0-9_]{0,63}$`)

// customFunctions are the functions dcdash adds to expr's built-ins.
var customFunctions = []string{"cidrHost", "inPrefix", "ipFamily", "reverseName"}

// validVarName checks the name of an instance variable.
func validVarName(name string) error {
	switch {
	case !varPattern.MatchString(name):
		return errors.New("a lower-case letter, then letters, digits or '_' (at most 64)")
	case slices.Contains(reservedVars, name):
		return fmt.Errorf("%s is reserved", name)
	case slices.Contains(builtin.Names, name) || slices.Contains(customFunctions, name):
		return fmt.Errorf("%s is the name of a function", name)
	}
	return nil
}

// Env holds the variables an expression is evaluated with.
type Env map[string]any

// Scope is what an expression can see of an instance.
type Scope struct {
	Input    map[string]any
	Vars     map[string]any
	Context  map[string]any
	Starter  map[string]any
	Instance map[string]any
}

// Env returns the variables of the scope: the instance variables by their names, and the
// reserved names.
func (s Scope) Env() Env {
	env := make(Env, len(s.Vars)+len(reservedVars))
	for k, v := range s.Vars {
		env[k] = v
	}
	env[VarInput] = orEmpty(s.Input)
	env[VarVars] = orEmpty(s.Vars)
	env[VarContext] = orEmpty(s.Context)
	env[VarStarter] = orEmpty(s.Starter)
	env[VarInstance] = orEmpty(s.Instance)
	return env
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// compiler compiles the expressions of one definition. known are the variables the
// definition can have; with open, unknown names are allowed too (variables of forms).
type compiler struct {
	known []string
	open  bool
	// only leaves out the reserved names: only known can be used (webhook triggers).
	only bool
}

// options returns the compile options; result adds the result of an action.
func (c compiler) options(result bool) []expr.Option {
	env := types.Map{}
	for _, n := range c.known {
		env[n] = types.Any
	}
	for _, n := range reservedVars {
		if c.only {
			break
		}
		if n != VarResult || result {
			env[n] = types.Any
		}
	}
	opts := []expr.Option{expr.Env(env), expr.MaxNodes(maxExprNodes), expr.Optimize(true)}
	if c.open {
		opts = append(opts, expr.AllowUndefinedVariables())
	}
	return append(opts, functions...)
}

// condition is a compiled condition.
type condition struct {
	src  string
	prog *vm.Program
}

// condition compiles a condition; result allows the result of an action.
func (c compiler) condition(src string, result bool) (*condition, error) {
	prog, err := expr.Compile(src, append(c.options(result), expr.AsBool())...)
	if err != nil {
		return nil, exprError(src, err)
	}
	return &condition{src: src, prog: prog}, nil
}

// Eval evaluates the condition.
func (c *condition) Eval(env Env) (bool, error) {
	v, err := run(c.prog, env)
	if err != nil {
		return false, fmt.Errorf("%s: %w", c.src, err)
	}
	b, _ := v.(bool)
	return b, nil
}

// evaluator is a compiled value of a mapping: a template, or a mapping or list of values.
type evaluator func(env Env) (any, error)

// value compiles a value of an input mapping: strings are templates, mappings and lists
// are compiled element by element, other values are constants.
func (c compiler) value(v any, result bool) (evaluator, error) {
	switch v := v.(type) {
	case string:
		return c.template(v, result)
	case map[string]any:
		fields := make(map[string]evaluator, len(v))
		for k, x := range v {
			ev, err := c.value(x, result)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			fields[k] = ev
		}
		return func(env Env) (any, error) {
			out := make(map[string]any, len(fields))
			for k, ev := range fields {
				x, err := ev(env)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", k, err)
				}
				out[k] = x
			}
			return out, nil
		}, nil
	case []any:
		items := make([]evaluator, len(v))
		for i, x := range v {
			ev, err := c.value(x, result)
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", i, err)
			}
			items[i] = ev
		}
		return func(env Env) (any, error) {
			out := make([]any, len(items))
			for i, ev := range items {
				x, err := ev(env)
				if err != nil {
					return nil, fmt.Errorf("[%d]: %w", i, err)
				}
				out[i] = x
			}
			return out, nil
		}, nil
	default:
		return func(Env) (any, error) { return v, nil }, nil
	}
}

// template compiles a string with ${...} expressions. A string that is exactly one
// expression keeps the type of its value; otherwise the values are written into the
// string. $${ is a literal ${.
func (c compiler) template(s string, result bool) (evaluator, error) {
	parts, err := splitTemplate(s)
	if err != nil {
		return nil, err
	}
	type piece struct {
		lit  string
		src  string
		prog *vm.Program
	}
	pieces := make([]piece, 0, len(parts))
	for _, p := range parts {
		if !p.expr {
			pieces = append(pieces, piece{lit: p.text})
			continue
		}
		prog, err := expr.Compile(p.text, c.options(result)...)
		if err != nil {
			return nil, exprError(p.text, err)
		}
		pieces = append(pieces, piece{src: p.text, prog: prog})
	}
	switch {
	case len(pieces) == 0:
		return func(Env) (any, error) { return "", nil }, nil
	case len(pieces) == 1 && pieces[0].prog == nil:
		lit := pieces[0].lit
		return func(Env) (any, error) { return lit, nil }, nil
	case len(pieces) == 1:
		p := pieces[0]
		return func(env Env) (any, error) {
			v, err := run(p.prog, env)
			if err != nil {
				return nil, fmt.Errorf("${%s}: %w", p.src, err)
			}
			return v, nil
		}, nil
	}
	return func(env Env) (any, error) {
		var b strings.Builder
		for _, p := range pieces {
			if p.prog == nil {
				b.WriteString(p.lit)
				continue
			}
			v, err := run(p.prog, env)
			if err != nil {
				return nil, fmt.Errorf("${%s}: %w", p.src, err)
			}
			s, err := toText(v)
			if err != nil {
				return nil, fmt.Errorf("${%s}: %w", p.src, err)
			}
			b.WriteString(s)
		}
		return b.String(), nil
	}, nil
}

// templatePart is a literal text or the source of an expression.
type templatePart struct {
	text string
	expr bool
}

// splitTemplate splits a string into literal texts and ${...} expressions. The end of an
// expression is the closing brace that matches its opening one, outside of string
// literals.
func splitTemplate(s string) ([]templatePart, error) {
	var (
		parts []templatePart
		lit   strings.Builder
	)
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "$${"):
			lit.WriteString("${")
			i += 3
		case strings.HasPrefix(s[i:], "${"):
			end, err := exprEnd(s, i+2)
			if err != nil {
				return nil, err
			}
			src := strings.TrimSpace(s[i+2 : end])
			if src == "" {
				return nil, errors.New("empty ${}")
			}
			if lit.Len() > 0 {
				parts = append(parts, templatePart{text: lit.String()})
				lit.Reset()
			}
			parts = append(parts, templatePart{text: src, expr: true})
			i = end + 1
		default:
			lit.WriteByte(s[i])
			i++
		}
	}
	if lit.Len() > 0 {
		parts = append(parts, templatePart{text: lit.String()})
	}
	return parts, nil
}

// exprEnd returns the index of the brace that closes the expression starting at i.
func exprEnd(s string, i int) (int, error) {
	depth := 1
	for ; i < len(s); i++ {
		switch c := s[i]; c {
		case '"', '\'', '`':
			for i++; i < len(s) && s[i] != c; i++ {
				if s[i] == '\\' && c != '`' {
					i++
				}
			}
			if i >= len(s) {
				return 0, errors.New("unterminated string in ${...}")
			}
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i, nil
			}
		}
	}
	return 0, errors.New("unterminated ${...}")
}

// exprError makes a compile error readable: expr's messages contain the source with a
// marker on further lines.
func exprError(src string, err error) error {
	msg, _, _ := strings.Cut(err.Error(), "\n")
	return fmt.Errorf("expression %q: %s", src, msg)
}

// run evaluates a program with a memory budget and returns a JSON-like value.
func run(prog *vm.Program, env Env) (any, error) {
	machine := vm.VM{MemoryBudget: memoryBudget}
	v, err := machine.Run(prog, map[string]any(env))
	if err != nil {
		msg, _, _ := strings.Cut(err.Error(), "\n")
		return nil, errors.New(msg)
	}
	return normalize(v)
}

// normalize turns a value into what a JSON round trip gives, with whole numbers as int,
// so that values are the same before and after they are stored.
func normalize(v any) (any, error) {
	switch v.(type) {
	case nil, bool, string, int, float64:
		return v, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("the value is not JSON: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return numbers(out), nil
}

func numbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return int(i)
		}
		f, _ := v.Float64()
		return f
	case map[string]any:
		for k, x := range v {
			v[k] = numbers(x)
		}
	case []any:
		for i, x := range v {
			v[i] = numbers(x)
		}
	}
	return v
}

// toText writes a value into a template: strings as they are, other values as JSON.
func toText(v any) (string, error) {
	switch v := v.(type) {
	case string:
		return v, nil
	case nil:
		return "", nil
	}
	raw, err := json.Marshal(v)
	return string(raw), err
}

// functions are the functions dcdash adds (documented in docs/workflows.md).
var functions = []expr.Option{
	// cidrHost("10.1.2.0/24", 5) is "10.1.2.5": the n-th address of a prefix.
	expr.Function("cidrHost", func(p ...any) (any, error) {
		prefix, err := netip.ParsePrefix(p[0].(string))
		if err != nil {
			return nil, err
		}
		return cidrHost(prefix.Masked(), p[1].(int))
	}, new(func(string, int) string)),
	// inPrefix("10.1.2.5", "10.1.2.0/24") is true.
	expr.Function("inPrefix", func(p ...any) (any, error) {
		addr, err := netip.ParseAddr(p[0].(string))
		if err != nil {
			return nil, err
		}
		prefix, err := netip.ParsePrefix(p[1].(string))
		if err != nil {
			return nil, err
		}
		return prefix.Contains(addr), nil
	}, new(func(string, string) bool)),
	// ipFamily("2001:db8::1") is 6.
	expr.Function("ipFamily", func(p ...any) (any, error) {
		addr, err := netip.ParseAddr(p[0].(string))
		if err != nil {
			return nil, err
		}
		if addr.Unmap().Is4() {
			return 4, nil
		}
		return 6, nil
	}, new(func(string) int)),
	// reverseName("10.1.2.5") is "5.2.1.10.in-addr.arpa.".
	expr.Function("reverseName", func(p ...any) (any, error) {
		return dns.ReverseAddr(p[0].(string))
	}, new(func(string) string)),
}

// cidrHost returns the n-th address of a prefix; negative n count from the end (-1 is the
// last address).
func cidrHost(prefix netip.Prefix, n int) (string, error) {
	bits := prefix.Addr().BitLen() - prefix.Bits()
	size := new(big.Int).Lsh(big.NewInt(1), uint(bits)) // #nosec G115 -- bits is 0..128
	off := big.NewInt(int64(n))
	if n < 0 {
		off.Add(off, size)
	}
	if off.Sign() < 0 || off.Cmp(size) >= 0 {
		return "", fmt.Errorf("%s has no host %d", prefix, n)
	}
	raw := prefix.Addr().AsSlice()
	sum := new(big.Int).Add(new(big.Int).SetBytes(raw), off).FillBytes(make([]byte, len(raw)))
	addr, _ := netip.AddrFromSlice(sum)
	return addr.String(), nil
}
