// SPDX-License-Identifier: GPL-3.0-or-later

package form

import (
	"context"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Codes of field errors; the browser shows a text for each.
const (
	CodeRequired = "required" // a required field is empty
	CodeInvalid  = "invalid"  // a rule failed (Rule names it)
	CodeType     = "type"     // the value has the wrong type for the element
	CodeOption   = "option"   // the value is not one of the options
	CodeUnknown  = "unknown"  // no visible field has this name
	CodeRange    = "range"    // the value is outside the allowed ranges (Allowed names them)
)

// The VM IDs Proxmox allows, and the data source of the ranges a cluster allows for new
// guests (rule vmid, task 28.8.7).
const (
	MinVMID      = 100
	MaxVMID      = 999999999
	VMIDSource   = "proxmox.vmids"
	vmidRuleName = "vmid"
)

// FieldError is a problem with the value of a field.
type FieldError struct {
	Field string `json:"field"`
	Code  string `json:"code"`
	// Rule is the rule that failed (code invalid).
	Rule string `json:"rule,omitempty"`
	// Allowed names the allowed values (code range), e.g. "1000-1999, 5000".
	Allowed string `json:"allowed,omitempty"`
}

// Errors are the problems of a submitted form.
type Errors []FieldError

func (e Errors) Error() string {
	parts := make([]string, 0, len(e))
	for _, f := range e {
		s := f.Field + ": " + f.Code
		if f.Rule != "" {
			s += " (" + f.Rule + ")"
		}
		parts = append(parts, s)
	}
	return "invalid form: " + strings.Join(parts, ", ")
}

// Sources loads the values of the options of a data source, with the permissions of the
// user who submits the form.
type Sources func(ctx context.Context, source string, params map[string]string) ([]any, error)

// Options are what a check needs besides the submitted values.
type Options struct {
	// Defaults replace the default values of the form (evaluated templates of user tasks).
	Defaults map[string]any
	// Sources loads the options of data sources; without it, fields with a data source
	// are refused.
	Sources Sources
}

// Validate checks submitted values like the browser does (ADR 0012) and returns the values
// of the visible fields. Hidden and disabled fields get their default values: the browser
// can't change them. Fields hidden by their conditions are left out. A failing data source
// is an error; problems with the values are Errors.
func (f *Form) Validate(ctx context.Context, values map[string]any, opts Options) (map[string]any, error) {
	var errs Errors
	for name := range values {
		if e, ok := f.Element(name); !ok || !e.HasValue() {
			errs = append(errs, FieldError{Field: name, Code: CodeUnknown})
		}
	}
	defaults := func(e *Element) any {
		if v, ok := opts.Defaults[e.Name]; ok {
			return v
		}
		return e.Default
	}

	// The values in the types of their elements, before the conditions.
	raw := map[string]any{}
	for _, e := range f.Elements {
		if !e.HasValue() {
			continue
		}
		v, given := values[e.Name]
		if e.Type == TypeHidden || e.Disabled {
			v, given = defaults(e), true
		}
		if !given {
			continue
		}
		cv, ok := coerce(e, v)
		if !ok {
			errs = append(errs, FieldError{Field: e.Name, Code: CodeType})
			continue
		}
		raw[e.Name] = cv
	}

	visible := f.visibility(raw)
	out := map[string]any{}
	for _, e := range f.Elements {
		if !e.HasValue() || !visible[e.Name] {
			continue
		}
		v, ok := raw[e.Name]
		if ok {
			out[e.Name] = v
		}
	}
	for _, e := range f.Elements {
		if !e.HasValue() || !visible[e.Name] || slices.ContainsFunc(errs, func(fe FieldError) bool { return fe.Field == e.Name }) {
			continue
		}
		if fe := e.check(out[e.Name], out); fe != nil {
			errs = append(errs, *fe)
			continue
		}
		if err := f.checkOptions(ctx, e, out, opts.Sources, &errs); err != nil {
			return nil, err
		}
		if err := checkVMID(ctx, e, out, opts.Sources, &errs); err != nil {
			return nil, err
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

// visibility evaluates the conditions: an element is visible if all its conditions hold
// with the values of visible fields (a hidden field counts as empty).
func (f *Form) visibility(values map[string]any) map[string]bool {
	vis := map[string]bool{}
	state := map[string]int{} // 1: being evaluated, 2: done
	var visit func(e *Element) bool
	visit = func(e *Element) bool {
		switch state[e.Name] {
		case 1:
			return false // a cycle hides the fields in it
		case 2:
			return vis[e.Name]
		}
		state[e.Name] = 1
		ok := true
		for _, c := range e.Conditions {
			other, found := f.Element(c.Field)
			var actual any
			if found && visit(other) {
				actual = values[c.Field]
			}
			if !c.holds(actual) {
				ok = false
				break
			}
		}
		state[e.Name], vis[e.Name] = 2, ok
		return ok
	}
	for _, e := range f.Elements {
		visit(e)
	}
	return vis
}

// holds compares like Vueform's conditions.
func (c Condition) holds(actual any) bool {
	switch c.Operator {
	case "empty":
		return isEmptyCondition(actual)
	case "not_empty":
		return !isEmptyCondition(actual)
	case "=", "in":
		return matches(actual, c.Value)
	case "!=", "not_in":
		return !matches(actual, c.Value)
	}
	return false
}

func isEmptyCondition(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	}
	return false
}

// matches is Vueform's ==: lists match if they share a value (or are both empty).
func matches(actual, expected any) bool {
	exp, expList := expected.([]any)
	act, actList := actual.([]any)
	switch {
	case expList && actList:
		if len(exp) == 0 {
			return len(act) == 0
		}
		return slices.ContainsFunc(act, func(a any) bool { return containsValue(exp, a) })
	case expList:
		return containsValue(exp, actual)
	case actList:
		return containsValue(act, expected)
	}
	return canon(actual) == canon(expected)
}

func containsValue(list []any, v any) bool {
	return slices.ContainsFunc(list, func(x any) bool { return canon(x) == canon(v) })
}

// canon is the text of a value for comparisons, with numbers in one form ("1" = 1 = 1.0).
func canon(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil && numberText.MatchString(x) {
			return formatNumber(f)
		}
		return x
	case float64:
		return formatNumber(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return fmt.Sprint(v)
}

var numberText = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// coerce checks the type of a value for its element and normalizes it: numbers of number
// inputs, lists as []any.
func coerce(e *Element, v any) (any, bool) {
	if v == nil {
		return nil, true
	}
	switch e.Type {
	case TypeCheckbox, TypeToggle:
		b, ok := v.(bool)
		return b, ok
	case TypeMultiselect, TypeTags, TypeCheckboxgroup:
		l, ok := v.([]any)
		if !ok {
			return nil, false
		}
		for _, x := range l {
			if !isScalar(x) {
				return nil, false
			}
		}
		return l, true
	case TypeSelect, TypeRadiogroup:
		return v, isScalar(v)
	case TypeDate:
		s, ok := v.(string)
		if ok && s != "" {
			if _, err := time.Parse(time.DateOnly, s); err != nil {
				return nil, false
			}
		}
		return s, ok
	case TypeText:
		if e.InputType == "number" {
			return number(v)
		}
	}
	switch x := v.(type) {
	case string:
		return x, true
	case float64, int, int64, bool:
		if e.Type == TypeHidden {
			return x, true
		}
	}
	if e.Type == TypeHidden {
		return v, true
	}
	return nil, false
}

// number reads a number input: a number, or a string with one ("" is empty).
func number(v any) (any, bool) {
	switch x := v.(type) {
	case float64:
		return intIfWhole(x), true
	case int, int64:
		return x, true
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return nil, true
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, false
		}
		return intIfWhole(f), true
	}
	return nil, false
}

func intIfWhole(f float64) any {
	if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		return int64(f)
	}
	return f
}

func isScalar(v any) bool {
	switch v.(type) {
	case string, float64, int, int64, bool:
		return true
	}
	return false
}

// filled is Vueform's "filled": not null, not an unchecked checkbox, not blank, not an
// empty list.
func filled(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return strings.TrimSpace(x) != ""
	case []any:
		return len(x) > 0
	}
	return true
}

// check runs the rules of an element on its value. A field without required may stay
// empty: its other rules only check a value (the browser adds nullable for it).
func (e *Element) check(v any, values map[string]any) *FieldError {
	required := slices.ContainsFunc(e.rules, func(r Rule) bool { return r.Name == "required" })
	if !filled(v) {
		if required {
			return &FieldError{Field: e.Name, Code: CodeRequired}
		}
		return nil
	}
	numeric := slices.ContainsFunc(e.rules, func(r Rule) bool { return r.Name == "numeric" || r.Name == "integer" })
	for _, r := range e.rules {
		if !r.holds(v, values, numeric) {
			return &FieldError{Field: e.Name, Code: CodeInvalid, Rule: r.Name}
		}
	}
	return nil
}

var (
	emailPattern = regexp.MustCompile(`^(([^<>()\[\]\\.,;:\s@"]+(\.[^<>()\[\]\\.,;:\s@"]+)*)|(".+"))@((\[[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\])|(([a-zA-Z\-0-9]+\.)+[a-zA-Z]{2,}))$`)
	uuidPattern  = regexp.MustCompile(`^(?i)[\da-f]{8}-[\da-f]{4}-[\da-f]{4}-[\da-f]{4}-[\da-f]{12}$`)
	alpha        = regexp.MustCompile(`^\p{L}*$`)
	alphaNum     = regexp.MustCompile(`^[\p{L}0-9]*$`)
	alphaDash    = regexp.MustCompile(`^[\p{L}0-9_-]*$`)
	digitsOnly   = regexp.MustCompile(`^\d+$`)
	integerText  = regexp.MustCompile(`^-?\d+$`)
	hexNumber    = regexp.MustCompile(`^(?i)0x[0-9a-f]+$`)
)

// holds checks one rule; numeric says whether sizes are numbers (a numeric or integer
// rule). Lists are checked element by element for the rules on single values.
func (r Rule) holds(v any, values map[string]any, numeric bool) bool {
	switch r.Name {
	case "required", "nullable":
		return true
	case "min", "max", "between", "size":
		size, ok := sizeOf(v, numeric)
		if !ok {
			return false
		}
		a, _ := strconv.ParseFloat(r.Args[0], 64)
		switch r.Name {
		case "min":
			return size >= a
		case "max":
			return size <= a
		case "size":
			return size == a
		}
		b, _ := strconv.ParseFloat(r.Args[1], 64)
		return size >= a && size <= b
	case "same":
		return canon(v) == canon(values[r.Args[0]])
	case "different":
		return canon(v) != canon(values[r.Args[0]])
	case "accepted":
		return slices.Contains([]string{"yes", "on", "1", "true"}, canon(v))
	case "boolean":
		switch x := v.(type) {
		case bool:
			return true
		case string:
			return x == "0" || x == "1"
		}
		c := canon(v)
		return c == "0" || c == "1"
	}
	if l, ok := v.([]any); ok {
		for _, x := range l {
			if !r.holds(x, values, numeric) {
				return false
			}
		}
		return true
	}
	s := canon(v)
	switch r.Name {
	case "integer":
		return integerText.MatchString(strings.TrimSpace(s))
	case "numeric":
		f, err := strconv.ParseFloat(s, 64)
		return err == nil && !math.IsInf(f, 0) && !strings.ContainsAny(s, " \t\n") && !hexNumber.MatchString(s)
	case "email":
		return emailPattern.MatchString(strings.ToLower(s))
	case "uuid":
		return uuidPattern.MatchString(s)
	case "alpha":
		return alpha.MatchString(s)
	case "alpha_num":
		return alphaNum.MatchString(s)
	case "alpha_dash":
		return alphaDash.MatchString(s)
	case "digits":
		n, _ := strconv.Atoi(r.Args[0])
		return digitsOnly.MatchString(s) && len(s) == n
	case "in":
		return slices.ContainsFunc(r.Args, func(a string) bool { return canon(a) == canon(strings.TrimSpace(s)) })
	case "not_in":
		return !slices.ContainsFunc(r.Args, func(a string) bool { return canon(a) == s })
	case "regex":
		return r.re.MatchString(s)
	case "not_regex":
		return !r.re.MatchString(s)
	}
	if check, ok := SharedRules[r.Name]; ok {
		return check(s)
	}
	return false
}

// sizeOf is the size min, max, between and size compare: the number itself (numeric),
// the length of a list, or the number of characters of a text.
func sizeOf(v any, numeric bool) (float64, bool) {
	if l, ok := v.([]any); ok {
		return float64(len(l)), true
	}
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	}
	s := canon(v)
	if numeric {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return f, err == nil
	}
	return float64(utf8.RuneCountInString(s)), true
}

// checkOptions checks that the value of a choice is one of its options; options of data
// sources are loaded again with the values of their parameters.
func (f *Form) checkOptions(ctx context.Context, e *Element, values map[string]any, sources Sources, errs *Errors) error {
	if e.Items == nil {
		return nil
	}
	v, ok := values[e.Name]
	if !ok || v == nil {
		return nil
	}
	var allowed []any
	if e.Items.Source == "" {
		for _, o := range e.Items.Options {
			allowed = append(allowed, o.Value)
		}
	} else {
		if sources == nil {
			return fmt.Errorf("form %s: no data sources to check %s", f.Name, e.Name)
		}
		params := map[string]string{}
		for _, field := range e.Items.Params {
			if slices.ContainsFunc(*errs, func(fe FieldError) bool { return fe.Field == field }) {
				return nil // the options depend on a value that is wrong already
			}
		}
		for p, field := range e.Items.Params {
			params[p] = canon(values[field])
		}
		var err error
		allowed, err = sources(ctx, e.Items.Source, params)
		if err != nil {
			return fmt.Errorf("data source %s: %w", e.Items.Source, err)
		}
	}
	chosen := []any{v}
	if l, ok := v.([]any); ok {
		chosen = l
	}
	for _, c := range chosen {
		if !containsValue(allowed, c) {
			*errs = append(*errs, FieldError{Field: e.Name, Code: CodeOption})
			return nil
		}
	}
	return nil
}

// checkVMID checks a value with the rule vmid:<field> against the ranges of VM IDs that the
// cluster in <field> allows (data source proxmox.vmids). Without data sources (a check
// without a user) the action checks the ID when it runs.
func checkVMID(ctx context.Context, e *Element, values map[string]any, sources Sources, errs *Errors) error {
	i := slices.IndexFunc(e.rules, func(r Rule) bool { return r.Name == vmidRuleName })
	v, ok := values[e.Name]
	if i < 0 || !ok || !filled(v) || sources == nil {
		return nil
	}
	field := e.rules[i].Args[0]
	if slices.ContainsFunc(*errs, func(fe FieldError) bool { return fe.Field == field }) {
		return nil // the cluster is wrong already
	}
	n, err := strconv.Atoi(strings.TrimSpace(canon(v)))
	if err != nil {
		return nil // the rule itself reported it
	}
	ranges, err := sources(ctx, VMIDSource, map[string]string{"cluster": canon(values[field])})
	if err != nil {
		return fmt.Errorf("data source %s: %w", VMIDSource, err)
	}
	var names []string
	for _, r := range ranges {
		s := canon(r)
		names = append(names, s)
		lo, hi, isRange := strings.Cut(s, "-")
		a, errA := strconv.Atoi(lo)
		b, errB := a, error(nil)
		if isRange {
			b, errB = strconv.Atoi(hi)
		}
		if errA == nil && errB == nil && n >= a && n <= b {
			return nil
		}
	}
	*errs = append(*errs, FieldError{Field: e.Name, Code: CodeRange, Allowed: strings.Join(names, ", ")})
	return nil
}

// IsURL reports whether s is an http, https or ftp URL with a host.
func IsURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && slices.Contains([]string{"http", "https", "ftp"}, strings.ToLower(u.Scheme)) &&
		u.Host != "" && u.Hostname() != "" && !strings.ContainsAny(s, " \t\n")
}

// IsIPv4 reports whether s is an IPv4 address in dotted decimal without leading zeros.
func IsIPv4(s string) bool { return isIPv4(s) }

// IsIPv6 reports whether s is an IPv6 address without zone.
func IsIPv6(s string) bool {
	if !strings.Contains(s, ":") {
		return false
	}
	a, err := netip.ParseAddr(s)
	return err == nil && a.Is6() && a.Zone() == ""
}

// formatNumber writes a number like JavaScript's String(): whole numbers below 1e21
// without exponent (999999999, not 9.99999999e+08), so that integer, digits and vmid see
// the digits that were entered.
func formatNumber(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}
