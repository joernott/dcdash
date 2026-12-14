// SPDX-License-Identifier: GPL-3.0-or-later

package form

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Rule is a parsed validation rule: its name and arguments (rules: ["min:3"]).
type Rule struct {
	Name string
	Args []string
	// re is the compiled expression of regex and not_regex.
	re *regexp.Regexp
}

// Arities of the rules: the number of arguments, -1 for one or more.
var ruleArgs = map[string]int{
	"required": 0, "nullable": 0, "min": 1, "max": 1, "between": 2, "size": 1,
	"integer": 0, "numeric": 0, "boolean": 0, "accepted": 0, "email": 0, "url": 0,
	"ip": 0, "ipv4": 0, "ipv6": 0, "uuid": 0, "alpha": 0, "alpha_num": 0, "alpha_dash": 0,
	"digits": 1, "in": -1, "not_in": -1, "regex": 1, "not_regex": 1, "same": 1, "different": 1,
	"mac": 0, "cidr": 0, "hostname": 0, "vmid": 1,
}

// Rules with numbers as arguments.
var numericArgs = map[string]bool{"min": true, "max": true, "between": true, "size": true, "digits": true}

// jsIncompatible are parts of Go regular expressions that JavaScript reads differently or
// not at all: flags groups, named groups in Go's syntax, \A, \z, POSIX classes and \Q...\E.
var jsIncompatible = regexp.MustCompile(`\(\?[a-zA-Z]|\(\?P<|\\[AzQE]|\[\[:`)

// RuleNames are the names of the rules, sorted.
func RuleNames() []string {
	out := make([]string, 0, len(ruleArgs))
	for n := range ruleArgs {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

func parseRules(rules []string) ([]Rule, error) {
	if len(rules) > maxRules {
		return nil, fmt.Errorf("at most %d", maxRules)
	}
	var (
		out  []Rule
		errs []error
	)
	for _, s := range rules {
		r, err := parseRule(s)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s, err))
			continue
		}
		out = append(out, r)
	}
	return out, errors.Join(errs...)
}

func parseRule(s string) (Rule, error) {
	name, args, hasArgs := strings.Cut(s, ":")
	n, ok := ruleArgs[name]
	if !ok {
		return Rule{}, fmt.Errorf("unknown rule (%s)", strings.Join(RuleNames(), ", "))
	}
	r := Rule{Name: name}
	if name == "regex" || name == "not_regex" {
		if args == "" {
			return Rule{}, errors.New("needs a regular expression")
		}
		if jsIncompatible.MatchString(args) {
			return Rule{}, errors.New("use only syntax that Go and JavaScript share: no (?flags), (?P<name>, \\A, \\z, \\Q, [[:class:]]")
		}
		re, err := regexp.Compile(args)
		if err != nil {
			return Rule{}, fmt.Errorf("invalid regular expression: %w", err)
		}
		r.Args, r.re = []string{args}, re
		return r, nil
	}
	if hasArgs {
		r.Args = strings.Split(args, ",")
	}
	switch {
	case n == -1 && len(r.Args) == 0:
		return Rule{}, errors.New("needs at least one value")
	case n >= 0 && len(r.Args) != n:
		return Rule{}, fmt.Errorf("needs %d arguments", n)
	}
	if numericArgs[name] {
		for _, a := range r.Args {
			if _, err := strconv.ParseFloat(a, 64); err != nil {
				return Rule{}, fmt.Errorf("%s is not a number", a)
			}
		}
	}
	return r, nil
}

var (
	macPattern    = regexp.MustCompile(`^(?i)[0-9a-f]{2}([:-]?)[0-9a-f]{2}([:-]?)[0-9a-f]{2}([:-]?)[0-9a-f]{2}([:-]?)[0-9a-f]{2}([:-]?)[0-9a-f]{2}$`)
	macDotted     = regexp.MustCompile(`^(?i)[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}$`)
	labelPattern  = regexp.MustCompile(`^(?i)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	ipv4Component = regexp.MustCompile(`^(0|[1-9][0-9]{0,2})$`)
)

// IsMac reports whether s is a MAC address: 00:11:22:aa:bb:cc, 00-11-..., 001122aabbcc
// or 0011.22aa.bbcc, with the same separator throughout.
func IsMac(s string) bool {
	if macDotted.MatchString(s) {
		return true
	}
	m := macPattern.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	for _, sep := range m[2:] {
		if sep != m[1] {
			return false
		}
	}
	return true
}

// IsCidr reports whether s is a network in CIDR notation; the address may have host bits.
func IsCidr(s string) bool {
	addr, bits, ok := strings.Cut(s, "/")
	if !ok || bits == "" || len(bits) > 3 || (len(bits) > 1 && bits[0] == '0') {
		return false
	}
	n, err := strconv.Atoi(bits)
	if err != nil || n < 0 {
		return false
	}
	if strings.Contains(addr, ":") {
		a, err := netip.ParseAddr(addr)
		return err == nil && a.Is6() && a.Zone() == "" && n <= 128
	}
	return isIPv4(addr) && n <= 32
}

// isIPv4 accepts dotted decimal addresses without leading zeros.
func isIPv4(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if !ipv4Component.MatchString(p) {
			return false
		}
		if v, _ := strconv.Atoi(p); v > 255 {
			return false
		}
	}
	return true
}

// IsHostname reports whether s is a host name (RFC 1123): labels of letters, digits and
// hyphens, at most 253 characters, optionally with a final dot.
func IsHostname(s string) bool {
	name := strings.TrimSuffix(s, ".")
	if name == "" || len(name) > 253 {
		return false
	}
	for _, l := range strings.Split(name, ".") {
		if !labelPattern.MatchString(l) {
			return false
		}
	}
	return true
}

// SharedRules are the rules dcdash implements itself in Go and in the browser (with the
// same cases in testdata/rules.json): its own mac, cidr, hostname and vmid, and url, ip,
// ipv4 and ipv6, which replace Vueform's (its url refuses private addresses).
var SharedRules = map[string]func(string) bool{
	"mac": IsMac, "cidr": IsCidr, "hostname": IsHostname, "vmid": IsVMID,
	"url": IsURL, "ip": func(s string) bool { return IsIPv4(s) || IsIPv6(s) }, "ipv4": IsIPv4, "ipv6": IsIPv6,
}

// IsVMID reports whether s is a VM ID that Proxmox allows (100 to 999999999). The rule
// vmid:<field> also checks it against the ranges of the cluster in <field> on the server
// (checkVMID).
func IsVMID(s string) bool {
	s = strings.TrimSpace(s)
	if !digitsOnly.MatchString(s) {
		return false
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= MinVMID && n <= MaxVMID
}
