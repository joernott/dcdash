// SPDX-License-Identifier: GPL-3.0-or-later

// Package form reads and checks the forms of workflows: files in the forms directory with
// a subset of Vueform's schema (docs/adr/0012-workflow-forms.md). The browser renders them
// with Vueform; the server checks the submitted values with the same rules.
package form

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Limits of a form.
const (
	maxFileSize  = 256 << 10
	maxElements  = 100
	maxContent   = 5000
	maxItems     = 500
	maxRules     = 20
	maxSourceLen = 64
)

// Element types.
const (
	TypeText          = "text"
	TypeTextarea      = "textarea"
	TypeSelect        = "select"
	TypeMultiselect   = "multiselect"
	TypeTags          = "tags"
	TypeRadiogroup    = "radiogroup"
	TypeCheckboxgroup = "checkboxgroup"
	TypeCheckbox      = "checkbox"
	TypeToggle        = "toggle"
	TypeDate          = "date"
	TypeHidden        = "hidden"
	TypeStatic        = "static"
)

// Fields every element with a value may have, and the fields of each type besides them.
var (
	valueFields = []string{"label", "info", "description", "default", "rules", "conditions", "columns", "disabled", "secret"}
	typeFields  = map[string][]string{
		TypeText:          {"placeholder", "input-type"},
		TypeTextarea:      {"placeholder"},
		TypeSelect:        {"placeholder", "items"},
		TypeMultiselect:   {"placeholder", "items"},
		TypeTags:          {"placeholder", "items"},
		TypeRadiogroup:    {"items"},
		TypeCheckboxgroup: {"items"},
		TypeCheckbox:      {"text"},
		TypeToggle:        {"text"},
		TypeDate:          {"placeholder"},
		TypeHidden:        {},
		TypeStatic:        {},
	}
	// A static element shows text and has no value.
	staticFields = []string{"label", "content", "tag", "conditions", "columns"}
	inputTypes   = []string{"text", "email", "password", "number", "url"}
	staticTags   = []string{"p", "h1", "h2", "h3", "h4"}
	operators    = []string{"=", "!=", "in", "not_in", "empty", "not_empty"}
	// Types with options; the value of the list types is a list.
	choiceTypes = []string{TypeSelect, TypeMultiselect, TypeTags, TypeRadiogroup, TypeCheckboxgroup}
	listTypes   = []string{TypeMultiselect, TypeTags, TypeCheckboxgroup}
)

var (
	// namePattern is the pattern of form names, the file names without extension.
	namePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)
	// FieldPattern is the pattern of field names: they become variables of the workflow.
	FieldPattern  = regexp.MustCompile(`^[a-z][A-Za-z0-9_]{0,63}$`)
	sourcePattern = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9_]*){0,2}$`)
	extensions    = []string{".yaml", ".json"}
)

// ValidName reports whether s is a valid form name.
func ValidName(s string) bool { return namePattern.MatchString(s) }

// Form is a form file.
type Form struct {
	// Name is the file name without extension.
	Name string `yaml:"-" json:"name"`
	// File is the path of the file, Hash the SHA-256 of its content.
	File    string    `yaml:"-" json:"-"`
	Hash    string    `yaml:"-" json:"-"`
	ModTime time.Time `yaml:"-" json:"-"`

	Title       Text       `yaml:"title" json:"title,omitempty"`
	Description Text       `yaml:"description" json:"description,omitempty"`
	Elements    []*Element `yaml:"-" json:"-"`

	content []byte
}

// Content returns the file content of the form.
func (f *Form) Content() []byte { return f.content }

// Element returns an element by its name.
func (f *Form) Element(name string) (*Element, bool) {
	i := slices.IndexFunc(f.Elements, func(e *Element) bool { return e.Name == name })
	if i < 0 {
		return nil, false
	}
	return f.Elements[i], true
}

// Fields returns the names of the elements with a value, in order.
func (f *Form) Fields() []string {
	var out []string
	for _, e := range f.Elements {
		if e.HasValue() {
			out = append(out, e.Name)
		}
	}
	return out
}

// SecretFields returns the names of the fields whose values are secret.
func (f *Form) SecretFields() []string {
	var out []string
	for _, e := range f.Elements {
		if e.Secret {
			out = append(out, e.Name)
		}
	}
	return out
}

// MarshalJSON writes the elements as an object in their order, as Vueform expects them.
func (f *Form) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`{"name":`)
	name, _ := json.Marshal(f.Name)
	b.Write(name)
	for _, t := range []struct {
		key  string
		text Text
	}{{"title", f.Title}, {"description", f.Description}} {
		if len(t.text) > 0 {
			v, err := json.Marshal(t.text)
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(&b, `,%q:`, t.key)
			b.Write(v)
		}
	}
	b.WriteString(`,"elements":{`)
	for i, e := range f.Elements {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(e.Name)
		v, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteString("}}")
	return b.Bytes(), nil
}

// Element is a field of a form, or a static text.
type Element struct {
	Name        string `yaml:"-" json:"-"`
	Type        string `yaml:"type" json:"type"`
	Label       Text   `yaml:"label" json:"label,omitempty"`
	Info        Text   `yaml:"info" json:"info,omitempty"`
	Description Text   `yaml:"description" json:"description,omitempty"`
	Placeholder Text   `yaml:"placeholder" json:"placeholder,omitempty"`
	// Text is the text next to a checkbox or toggle.
	Text Text `yaml:"text" json:"text,omitempty"`
	// Default is the value at the start: for user tasks a string may be a template with
	// expressions over the instance (${...}).
	Default    any         `yaml:"default" json:"default,omitempty"`
	Rules      []string    `yaml:"rules" json:"rules,omitempty"`
	Items      *Items      `yaml:"items" json:"items,omitempty"`
	InputType  string      `yaml:"input-type" json:"input-type,omitempty"`
	Conditions []Condition `yaml:"conditions" json:"conditions,omitempty"`
	Columns    any         `yaml:"columns" json:"columns,omitempty"`
	Disabled   bool        `yaml:"disabled" json:"disabled,omitempty"`
	// Secret values are encrypted in the database and shown as [secret].
	Secret  bool   `yaml:"secret" json:"secret,omitempty"`
	Content Text   `yaml:"content" json:"content,omitempty"`
	Tag     string `yaml:"tag" json:"tag,omitempty"`

	// Line is the line of the element in its file, for error messages.
	Line int `yaml:"-" json:"-"`

	set   []string
	rules []Rule
}

// HasValue reports whether the element has a value (all but static ones).
func (e *Element) HasValue() bool { return e.Type != TypeStatic }

// IsList reports whether the value of the element is a list.
func (e *Element) IsList() bool { return slices.Contains(listTypes, e.Type) }

// ParsedRules returns the parsed validation rules.
func (e *Element) ParsedRules() []Rule { return e.rules }

// Items are the options of a choice: fixed ones, or those of a data source.
type Items struct {
	// Options are fixed options, in order.
	Options []Option `json:"-"`
	// Source names a data source; Params maps its parameters to fields of the form.
	Source string            `json:"source,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

// Option is a fixed option: a value and its label.
type Option struct {
	Value any  `yaml:"value" json:"value"`
	Label Text `yaml:"label" json:"label"`
}

// UnmarshalYAML accepts {source, params}, a mapping value -> label, or a list of
// {value, label}.
func (it *Items) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.SequenceNode:
		return n.Decode(&it.Options)
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "source" {
				var src struct {
					Source string            `yaml:"source"`
					Params map[string]string `yaml:"params"`
				}
				return decodeStrict(n, &src, func() { it.Source, it.Params = src.Source, src.Params })
			}
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			var label Text
			if err := n.Content[i+1].Decode(&label); err != nil {
				return err
			}
			it.Options = append(it.Options, Option{Value: n.Content[i].Value, Label: label})
		}
		return nil
	}
	return errors.New("items: a mapping of values to labels, a list of {value, label} or {source, params}")
}

// MarshalJSON writes fixed options as a list.
func (it *Items) MarshalJSON() ([]byte, error) {
	if it.Source != "" {
		type source Items
		return json.Marshal((*source)(it))
	}
	return json.Marshal(it.Options)
}

func decodeStrict(n *yaml.Node, v any, done func()) error {
	data, err := yaml.Marshal(n)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return err
	}
	done()
	return nil
}

// Condition shows an element only if another field has a value: [field, value] or
// [field, operator, value]; empty and not_empty have no value.
type Condition struct {
	Field    string
	Operator string
	Value    any
}

// UnmarshalYAML reads the list form.
func (c *Condition) UnmarshalYAML(n *yaml.Node) error {
	var l []any
	if err := n.Decode(&l); err != nil || len(l) < 2 || len(l) > 3 {
		return errors.New("a condition is [field, value] or [field, operator, value]")
	}
	field, ok := l[0].(string)
	if !ok {
		return errors.New("the first entry of a condition is a field name")
	}
	c.Field = field
	if len(l) == 2 {
		if op, ok := l[1].(string); ok && (op == "empty" || op == "not_empty") {
			c.Operator = op
			return nil
		}
		c.Operator, c.Value = "=", l[1]
		return nil
	}
	op, ok := l[1].(string)
	if !ok {
		return errors.New("the operator of a condition is a string")
	}
	c.Operator, c.Value = op, l[2]
	return nil
}

// MarshalJSON writes the list form.
func (c Condition) MarshalJSON() ([]byte, error) {
	if c.Operator == "empty" || c.Operator == "not_empty" {
		return json.Marshal([]any{c.Field, c.Operator})
	}
	return json.Marshal([]any{c.Field, c.Operator, c.Value})
}

// Files lists the form files of dir: *.yaml and *.json, not hidden, not in subdirectories.
func Files(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && slices.Contains(extensions, filepath.Ext(e.Name())) {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	return paths, nil
}

// Load reads the form files of dir. Invalid files are skipped and returned as errors. A
// missing directory is no error.
func Load(dir string) (map[string]*Form, []error) {
	paths, err := Files(dir)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]*Form{}, nil
	}
	if err != nil {
		return map[string]*Form{}, []error{fmt.Errorf("forms: %w", err)}
	}
	return LoadFiles(paths)
}

// LoadFiles reads form files. Invalid files and a second file with the same name are
// skipped and returned as errors naming the file.
func LoadFiles(paths []string) (map[string]*Form, []error) {
	out := map[string]*Form{}
	var errs []error
	for _, path := range paths {
		f, err := LoadFile(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if o, ok := out[f.Name]; ok {
			errs = append(errs, fmt.Errorf("%s: the form %q is already defined by %s", path, f.Name, o.File))
			continue
		}
		out[f.Name] = f
	}
	return out, errs
}

// LoadFile reads and checks one form file. Errors name the file.
func LoadFile(path string) (*Form, error) {
	f, err := loadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return f, nil
}

func loadFile(path string) (*Form, error) {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	if !slices.Contains(extensions, ext) {
		return nil, errors.New("the file name must end in .yaml or .json")
	}
	fh, err := os.Open(path) // #nosec G304 -- a form file in the configured directory or named on the CLI
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	info, err := fh.Stat()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(fh, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	f, err := Parse(strings.TrimSuffix(base, ext), data)
	if err != nil {
		return nil, err
	}
	f.File, f.ModTime = path, info.ModTime()
	return f, nil
}

// file is the top level of a form file.
type file struct {
	Title       Text      `yaml:"title"`
	Description Text      `yaml:"description"`
	Elements    yaml.Node `yaml:"elements"`
}

// Parse decodes and checks the content of a form file named name.
func Parse(name string, data []byte) (*Form, error) {
	if !ValidName(name) {
		return nil, errors.New("the file name must be <name>.yaml or <name>.json; names have lower-case letters, digits and '-' (at most 64)")
	}
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("file too large (at most %d KiB)", maxFileSize>>10)
	}
	var top file
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&top); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the file is empty")
		}
		return nil, cleanError(err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("only one document per file")
	}
	f := &Form{Name: name, Title: top.Title, Description: top.Description}
	var p problems
	if err := f.Title.Validate(false); err != nil {
		p.add(nil, "title: %v", err)
	}
	if err := f.Description.Validate(false); err != nil {
		p.add(nil, "description: %v", err)
	}
	switch n := &top.Elements; {
	case n.Kind == 0:
		p.add(nil, "elements: required")
	case n.Kind != yaml.MappingNode:
		p.add(nil, "elements: a mapping of field names to elements (line %d)", n.Line)
	case len(n.Content) == 0:
		p.add(nil, "elements: required")
	case len(n.Content)/2 > maxElements:
		p.add(nil, "elements: at most %d", maxElements)
	default:
		for i := 0; i+1 < len(n.Content); i += 2 {
			e, err := decodeElement(n.Content[i], n.Content[i+1])
			if err != nil {
				p = append(p, err)
				continue
			}
			if _, dup := f.Element(e.Name); dup {
				p.add(e, "used twice")
				continue
			}
			f.Elements = append(f.Elements, e)
		}
	}
	if len(p) == 0 {
		for _, e := range f.Elements {
			f.check(e, &p)
		}
	}
	if len(p) > 0 {
		return nil, errors.Join(p...)
	}
	sum := sha256.Sum256(data)
	f.Hash, f.content = hex.EncodeToString(sum[:]), bytes.Clone(data)
	return f, nil
}

// decodeElement decodes one element and notes which fields it sets.
func decodeElement(key, value *yaml.Node) (*Element, error) {
	e := &Element{Name: key.Value, Line: key.Line}
	if value.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("element %q (line %d): a mapping with type and the other fields", e.Name, key.Line)
	}
	for i := 0; i+1 < len(value.Content); i += 2 {
		k := value.Content[i]
		if !isElementField(k.Value) {
			return nil, fmt.Errorf("element %q (line %d): unknown field %s", e.Name, k.Line, k.Value)
		}
		e.set = append(e.set, k.Value)
	}
	if err := value.Decode(e); err != nil {
		return nil, fmt.Errorf("element %q (line %d): %w", e.Name, key.Line, cleanError(err))
	}
	return e, nil
}

// isElementField reports whether an element of some type may have the field.
func isElementField(name string) bool {
	if name == "type" || slices.Contains(valueFields, name) || slices.Contains(staticFields, name) {
		return true
	}
	for _, fields := range typeFields {
		if slices.Contains(fields, name) {
			return true
		}
	}
	return false
}

// problems collects the errors of a form.
type problems []error

func (p *problems) add(e *Element, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if e != nil {
		msg = fmt.Sprintf("element %q (line %d): %s", e.Name, e.Line, msg)
	}
	*p = append(*p, errors.New(msg))
}

// check checks an element against the rules of its type and the other elements.
func (f *Form) check(e *Element, p *problems) {
	if !FieldPattern.MatchString(e.Name) {
		p.add(e, "name: a lower-case letter, then letters, digits or '_' (at most 64)")
	}
	extra, ok := typeFields[e.Type]
	if !ok {
		types := make([]string, 0, len(typeFields))
		for t := range typeFields {
			types = append(types, t)
		}
		slices.Sort(types)
		p.add(e, "type: one of %s", strings.Join(types, ", "))
		return
	}
	allowed := append(slices.Clone(valueFields), extra...)
	if e.Type == TypeStatic {
		allowed = staticFields
	}
	for _, field := range e.set {
		if field != "type" && !slices.Contains(allowed, field) {
			p.add(e, "%s: not allowed for %s", field, e.Type)
		}
	}
	for _, t := range []struct {
		name string
		text Text
		max  int
	}{{"label", e.Label, MaxTextLength}, {"info", e.Info, MaxTextLength}, {"description", e.Description, MaxTextLength},
		{"placeholder", e.Placeholder, MaxTextLength}, {"text", e.Text, MaxTextLength}, {"content", e.Content, maxContent}} {
		if err := t.text.validate(false, t.max); err != nil {
			p.add(e, "%s: %v", t.name, err)
		}
	}
	switch e.Type {
	case TypeText:
		if e.InputType != "" && !slices.Contains(inputTypes, e.InputType) {
			p.add(e, "input-type: one of %s", strings.Join(inputTypes, ", "))
		}
	case TypeStatic:
		if len(e.Content) == 0 && len(e.Label) == 0 {
			p.add(e, "content: required")
		}
		if e.Tag != "" && !slices.Contains(staticTags, e.Tag) {
			p.add(e, "tag: one of %s", strings.Join(staticTags, ", "))
		}
	}
	if slices.Contains(choiceTypes, e.Type) {
		f.checkItems(e, p)
	}
	if e.Secret && !slices.Contains([]string{TypeText, TypeTextarea, TypeHidden}, e.Type) {
		p.add(e, "secret: only text, textarea and hidden fields can be secret")
	}
	rules, err := parseRules(e.Rules)
	if err != nil {
		p.add(e, "rules: %v", err)
	}
	e.rules = rules
	for _, r := range rules {
		if (r.Name == "same" || r.Name == "different" || r.Name == "vmid") && !f.isField(r.Args[0], e) {
			p.add(e, "rules: %s: %s is not another field of the form", r.Name, r.Args[0])
		}
	}
	for i, c := range e.Conditions {
		switch {
		case !slices.Contains(operators, c.Operator):
			p.add(e, "conditions[%d]: the operator is one of %s", i, strings.Join(operators, ", "))
		case !f.isField(c.Field, e):
			p.add(e, "conditions[%d]: %s is not another field of the form", i, c.Field)
		case (c.Operator == "in" || c.Operator == "not_in") && !isList(c.Value):
			p.add(e, "conditions[%d]: %s needs a list of values", i, c.Operator)
		}
	}
	if err := checkColumns(e.Columns); err != nil {
		p.add(e, "columns: %v", err)
	}
	if e.Type == TypeHidden && e.Default == nil {
		p.add(e, "default: required for hidden fields")
	}
}

func (f *Form) checkItems(e *Element, p *problems) {
	it := e.Items
	switch {
	case it == nil:
		if e.Type != TypeTags {
			p.add(e, "items: required for %s", e.Type)
		}
	case it.Source != "":
		if len(it.Source) > maxSourceLen || !sourcePattern.MatchString(it.Source) {
			p.add(e, "items.source: a name like switches or switch.ports")
		}
		for param, field := range it.Params {
			if !FieldPattern.MatchString(param) {
				p.add(e, "items.params: %q is not a parameter name", param)
			}
			if !f.isField(field, e) {
				p.add(e, "items.params.%s: %s is not another field of the form", param, field)
			}
		}
	case len(it.Options) == 0:
		p.add(e, "items: at least one option")
	case len(it.Options) > maxItems:
		p.add(e, "items: at most %d options", maxItems)
	default:
		seen := map[string]bool{}
		for i, o := range it.Options {
			switch o.Value.(type) {
			case string, int, float64, bool:
			default:
				p.add(e, "items[%d].value: a string, number or boolean", i)
				continue
			}
			k := fmt.Sprint(o.Value)
			if seen[k] {
				p.add(e, "items: the value %s is used twice", k)
			}
			seen[k] = true
			if err := o.Label.Validate(true); err != nil {
				p.add(e, "items[%d].label: %v", i, err)
			}
		}
	}
}

// isField reports whether name is a field with a value other than e.
func (f *Form) isField(name string, e *Element) bool {
	o, ok := f.Element(name)
	return ok && o != e && o.HasValue()
}

func isList(v any) bool {
	_, ok := v.([]any)
	return ok
}

// checkColumns accepts Vueform's column sizes: a number from 1 to 12, or a mapping of
// breakpoints (default, sm, md, lg, xl) or parts (container, label, wrapper) to them.
func checkColumns(v any) error {
	switch c := v.(type) {
	case nil:
		return nil
	case int:
		if c < 1 || c > 12 {
			return errors.New("sizes are 1 to 12")
		}
		return nil
	case map[string]any:
		for k, x := range c {
			if !slices.Contains([]string{"default", "sm", "md", "lg", "xl", "container", "label", "wrapper"}, k) {
				return fmt.Errorf("unknown key %s", k)
			}
			if err := checkColumns(x); err != nil {
				return err
			}
		}
		return nil
	}
	return errors.New("a size from 1 to 12, or a mapping of sizes")
}

// cleanError shortens the messages of the YAML decoder.
func cleanError(err error) error {
	msg := strings.TrimPrefix(err.Error(), "yaml: ")
	msg = strings.NewReplacer("in type form.file", "at the top level", "in type form.Element", "",
		"in type form.Option", "", "unmarshal errors:\n  ", "").Replace(msg)
	return errors.New(strings.TrimSpace(msg))
}
