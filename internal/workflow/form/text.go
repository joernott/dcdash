// SPDX-License-Identifier: GPL-3.0-or-later

package form

import (
	"errors"
	"fmt"
	"slices"

	"go.yaml.in/yaml/v3"
)

// Text is a text in several languages: {en: ..., de: ...}. A plain string is English.
type Text map[string]string

// Languages of texts; English is required, the others fall back to it.
var Languages = []string{"en", "de"}

// MaxTextLength limits titles, names, labels and descriptions.
const MaxTextLength = 500

// UnmarshalYAML accepts a string or a mapping of languages.
func (t *Text) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*t = Text{"en": n.Value}
		return nil
	}
	m := map[string]string{}
	if err := n.Decode(&m); err != nil {
		return err
	}
	*t = m
	return nil
}

// In returns the text in a language, or the English one.
func (t Text) In(lang string) string {
	if s, ok := t[lang]; ok && s != "" {
		return s
	}
	return t["en"]
}

// Validate checks the languages and lengths of a text; an English text is required if the
// text is set, and the text itself if required.
func (t Text) Validate(required bool) error {
	return t.validate(required, MaxTextLength)
}

func (t Text) validate(required bool, maxLength int) error {
	if len(t) == 0 {
		if required {
			return errors.New("required")
		}
		return nil
	}
	for lang, s := range t {
		if !slices.Contains(Languages, lang) {
			return fmt.Errorf("unknown language %q (en, de)", lang)
		}
		if len(s) > maxLength {
			return fmt.Errorf("%s: at most %d characters", lang, maxLength)
		}
	}
	if t["en"] == "" {
		return errors.New("the English text (en) is required")
	}
	return nil
}
