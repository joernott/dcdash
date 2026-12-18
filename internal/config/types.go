// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"
)

// Duration is a time.Duration that is written as a Go duration string ("15s", "8h") in YAML.
type Duration time.Duration

// UnmarshalYAML implements yaml.Unmarshaler.
func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	var s string
	if err := n.Decode(&s); err != nil {
		return err
	}
	v, err := parseDuration(s)
	if err != nil {
		return fmt.Errorf("line %d: invalid duration %q: %w", n.Line, s, err)
	}
	*d = Duration(v)
	return nil
}

// parseDuration accepts Go durations ("90m", "8h") and whole days ("365d").
func parseDuration(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n >= 0 && n <= 100*365 {
			return time.Duration(n) * 24 * time.Hour, nil
		}
	}
	return time.ParseDuration(s)
}

// MarshalYAML implements yaml.Marshaler.
func (d Duration) MarshalYAML() (any, error) { return time.Duration(d).String(), nil }

// D returns the value as time.Duration.
func (d Duration) D() time.Duration { return time.Duration(d) }

// Secret is a sensitive configuration value. In YAML it is given as
//
//   - "env:NAME"   the value of environment variable NAME
//   - "file:/path" the content of the file (one trailing newline is removed)
//   - anything else is used literally
//
// so that configuration files can be shared without containing secrets.
// Secrets are never printed: String, MarshalYAML and MarshalJSON return a mask.
type Secret struct {
	value string
	// path is the file of a "file:" secret.
	path string
}

const secretMask = "********"

// NewSecret creates a secret from a literal value.
func NewSecret(v string) Secret { return Secret{value: v} }

// UnmarshalYAML implements yaml.Unmarshaler.
func (s *Secret) UnmarshalYAML(n *yaml.Node) error {
	var raw string
	if err := n.Decode(&raw); err != nil {
		return err
	}
	v, err := resolveSecret(raw)
	if err != nil {
		return fmt.Errorf("line %d: %w", n.Line, err)
	}
	s.value = v
	if p, ok := strings.CutPrefix(raw, "file:"); ok {
		s.path = p
	}
	return nil
}

// NewFileSecret creates a secret read from the file path (tests).
func NewFileSecret(v, path string) Secret { return Secret{value: v, path: path} }

// Path returns the file of a "file:" secret, or "" for other secrets.
func (s Secret) Path() string { return s.path }

func resolveSecret(raw string) (string, error) {
	switch {
	case strings.HasPrefix(raw, "env:"):
		name := strings.TrimPrefix(raw, "env:")
		v, ok := os.LookupEnv(name)
		if !ok {
			return "", fmt.Errorf("secret: environment variable %q is not set", name)
		}
		return v, nil
	case strings.HasPrefix(raw, "file:"):
		path := strings.TrimPrefix(raw, "file:")
		b, err := os.ReadFile(path) // #nosec G304 -- path is given by the administrator
		if err != nil {
			return "", fmt.Errorf("secret: %w", err)
		}
		checkSecretFile(path)
		// Editors often add blank lines at the end; a secret never ends in a
		// line break.
		return strings.TrimRight(string(b), "\r\n"), nil
	default:
		return raw, nil
	}
}

// Value returns the secret in clear text.
func (s Secret) Value() string { return s.value }

// IsSet reports whether the secret is non-empty.
func (s Secret) IsSet() bool { return s.value != "" }

// String implements fmt.Stringer and never reveals the value.
func (s Secret) String() string {
	if s.value == "" {
		return ""
	}
	return secretMask
}

// MarshalYAML implements yaml.Marshaler and never reveals the value.
func (s Secret) MarshalYAML() (any, error) { return s.String(), nil }

// MarshalJSON implements json.Marshaler and never reveals the value.
func (s Secret) MarshalJSON() ([]byte, error) { return []byte(`"` + s.String() + `"`), nil }

// secretWarnings collects warnings about secret files while a configuration
// is parsed; Load returns them.
var secretWarnings struct {
	mu   sync.Mutex
	list []string
}

// checkSecretFile warns if a secret file is accessible by other users, like
// checkPermissions for the configuration file.
func checkSecretFile(path string) {
	if runtime.GOOS == "windows" {
		return
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm()&0o007 == 0 {
		return
	}
	secretWarnings.mu.Lock()
	defer secretWarnings.mu.Unlock()
	secretWarnings.list = append(secretWarnings.list, fmt.Sprintf(
		"secret file %s is accessible by other users (mode %04o); consider chmod 0640 or 0600", path, fi.Mode().Perm()))
}

// configWarning adds a warning about the configuration being parsed, e.g. a
// deprecated key; Load returns it.
func configWarning(format string, args ...any) {
	secretWarnings.mu.Lock()
	defer secretWarnings.mu.Unlock()
	secretWarnings.list = append(secretWarnings.list, fmt.Sprintf(format, args...))
}

// takeSecretWarnings returns and clears the collected warnings.
func takeSecretWarnings() []string {
	secretWarnings.mu.Lock()
	defer secretWarnings.mu.Unlock()
	w := secretWarnings.list
	secretWarnings.list = nil
	return w
}
