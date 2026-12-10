// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// BindKey is a key statement of a BIND key file, as written by tsig-keygen,
// ddns-confgen or rndc-confgen -a.
type BindKey struct {
	Name      string
	Algorithm string
	Secret    string
}

var (
	bindKeyBlock     = regexp.MustCompile(`(?s)\bkey\s+(?:"([^"]+)"|([^\s{"]+))\s*\{(.*?)\}\s*;`)
	bindKeyAlgorithm = regexp.MustCompile(`\balgorithm\s+"?([A-Za-z0-9.-]+)"?\s*;`)
	bindKeySecret    = regexp.MustCompile(`\bsecret\s+"([^"]*)"\s*;`)
	bindKeyComment   = regexp.MustCompile(`(?m)/\*(?s:.*?)\*/|^[ \t]*(?:#|//).*$`)
)

// ParseBindKeys returns the key statements in s. It returns nil if s isn't a
// key file, for example a plain secret.
func ParseBindKeys(s string) []BindKey {
	s = bindKeyComment.ReplaceAllString(s, "")
	var keys []BindKey
	for _, m := range bindKeyBlock.FindAllStringSubmatch(s, -1) {
		k := BindKey{Name: strings.TrimSuffix(m[1]+m[2], ".")}
		if a := bindKeyAlgorithm.FindStringSubmatch(m[3]); a != nil {
			k.Algorithm = strings.ToLower(a[1])
		}
		if sec := bindKeySecret.FindStringSubmatch(m[3]); sec != nil {
			k.Secret = sec[1]
		}
		keys = append(keys, k)
	}
	return keys
}

// FindBindKey returns the key named name from a key file, or its only key
// when name is empty.
func FindBindKey(keys []BindKey, name string) (BindKey, error) {
	name = strings.TrimSuffix(name, ".")
	if name == "" {
		if len(keys) != 1 {
			return BindKey{}, fmt.Errorf("the key file has %d keys; set the key name", len(keys))
		}
		return keys[0], nil
	}
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		if strings.EqualFold(k.Name, name) {
			return k, nil
		}
		names = append(names, fmt.Sprintf("%q", k.Name))
	}
	return BindKey{}, fmt.Errorf("the key file has no key %q, only %s", name, strings.Join(names, ", "))
}

// resolveKey takes the name, algorithm and secret of the TSIG key from a BIND
// key file given as tsig_secret, and applies the default algorithm. Problems
// are reported by validateKey.
func (r *RFC2136) resolveKey() {
	if keys := ParseBindKeys(r.TSIGSecret.Value()); keys != nil {
		k, err := FindBindKey(keys, r.TSIGKey)
		switch {
		case err != nil:
			r.keyErr = "tsig_secret: " + err.Error()
		case k.Secret == "":
			r.keyErr = fmt.Sprintf("tsig_secret: key %q in the key file has no secret", k.Name)
		case r.TSIGAlgorithm != "" && k.Algorithm != "" && r.TSIGAlgorithm != k.Algorithm:
			r.keyErr = fmt.Sprintf("tsig_algorithm %q: the key file has %q for key %q; leave tsig_algorithm out",
				r.TSIGAlgorithm, k.Algorithm, k.Name)
		default:
			r.TSIGSecret = Secret{value: k.Secret, path: r.TSIGSecret.path}
			if r.TSIGKey == "" {
				r.TSIGKey = k.Name
			}
			if r.TSIGAlgorithm == "" {
				r.TSIGAlgorithm = k.Algorithm
			}
		}
	}
	if r.TSIGAlgorithm == "" {
		r.TSIGAlgorithm = "hmac-sha256"
	}
}

// validateKey checks the TSIG key; pre ends with ".".
func (r RFC2136) validateKey(pre string, add func(string, ...any)) {
	if r.keyErr != "" {
		add("%s%s", pre, r.keyErr)
		return
	}
	if r.TSIGKey == "" || !r.TSIGSecret.IsSet() {
		add("%stsig_key and tsig_secret: required (tsig_secret can be the BIND key file)", pre)
	} else if _, err := base64.StdEncoding.DecodeString(r.TSIGSecret.Value()); err != nil {
		add("%stsig_secret: not a base64 secret or a BIND key file (%v)", pre, err)
	}
	if !slices.Contains(tsigAlgorithms, r.TSIGAlgorithm) {
		add("%stsig_algorithm %q: must be one of %s", pre, r.TSIGAlgorithm, strings.Join(tsigAlgorithms, ", "))
	}
}
