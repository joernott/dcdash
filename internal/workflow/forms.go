// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/workflow/form"
)

// bundleMagic starts the stored content of a version with forms: the workflow file and its
// forms, so that an instance keeps the forms it started with (ADR 0012).
const bundleMagic = "#dcdash-workflow-bundle 1\n"

// bundle is the stored content of a version with forms.
type bundle struct {
	Workflow string            `json:"workflow"`
	Forms    map[string]string `json:"forms"`
}

// Form returns a form the definition uses, by name.
func (d *Definition) Form(name string) (*form.Form, bool) {
	f, ok := d.forms[name]
	return f, ok
}

// StartForm returns the form of the start event, if it has one.
func (d *Definition) StartForm() (*form.Form, bool) {
	for i := range d.Elements {
		if e := &d.Elements[i]; e.Type == TypeStartEvent && e.Form != "" {
			return d.Form(e.Form)
		}
	}
	return nil, false
}

// CheckForms gives the definitions their forms and checks them together: the forms must
// exist, the fields of user task forms are instance variables, and the expressions are
// compiled again, so that unknown names are errors. Definitions with errors are left out.
func CheckForms(defs []*Definition, forms map[string]*form.Form) ([]*Definition, []error) {
	var (
		kept []*Definition
		errs []error
	)
	for _, d := range defs {
		if err := d.attachForms(forms); err != nil {
			where := d.File
			if where == "" {
				where = d.Name
			}
			errs = append(errs, fmt.Errorf("%s: %w", where, err))
			continue
		}
		kept = append(kept, d)
	}
	return kept, errs
}

// attachForms checks the definition with its forms and keeps them. With forms, the content
// and hash of the definition become those of the bundle.
func (d *Definition) attachForms(forms map[string]*form.Form) error {
	var (
		p      problems
		used   = map[string]*form.Form{}
		fields = []string{}
	)
	for i := range d.Elements {
		e := &d.Elements[i]
		if e.Form == "" {
			continue
		}
		f, ok := forms[e.Form]
		if !ok {
			p.add(e, "form: %s doesn't exist or is invalid", e.Form)
			continue
		}
		used[e.Form] = f
		switch e.Type {
		case TypeUserTask:
			for _, name := range f.Fields() {
				if err := validVarName(name); err != nil {
					p.add(e, "form %s: field %s: %v", f.Name, name, err)
				} else if !slices.Contains(fields, name) {
					fields = append(fields, name)
				}
			}
		case TypeStartEvent:
			d.checkStartForm(e, f, &p)
		}
	}
	if len(p) > 0 {
		return errors.Join(p...)
	}
	c := d.compileExpressions(&p, fields)
	d.defaults = map[string]map[string]evaluator{}
	for i := range d.Elements {
		e := &d.Elements[i]
		if e.Type != TypeUserTask {
			continue
		}
		for _, fe := range used[e.Form].Elements {
			if fe.Default == nil || !fe.HasValue() {
				continue
			}
			ev, err := c.value(fe.Default, false)
			if err != nil {
				p.add(e, "form %s: %s: default: %v", e.Form, fe.Name, err)
				continue
			}
			if d.defaults[e.ID] == nil {
				d.defaults[e.ID] = map[string]evaluator{}
			}
			d.defaults[e.ID][fe.Name] = ev
		}
	}
	if len(p) > 0 {
		return errors.Join(p...)
	}
	d.forms = used
	if f, ok := d.StartForm(); ok {
		// Secret fields of the start form are kept like secret properties of the schema.
		for _, s := range f.SecretFields() {
			if !slices.Contains(d.secretInputs, s) {
				d.secretInputs = append(d.secretInputs, s)
			}
		}
		slices.Sort(d.secretInputs)
	}
	if len(used) > 0 {
		b := bundle{Workflow: string(d.workflowContent()), Forms: map[string]string{}}
		for name, f := range used {
			b.Forms[name] = string(f.Content())
		}
		data, err := json.Marshal(b)
		if err != nil {
			return err
		}
		d.content = append([]byte(bundleMagic), data...)
		sum := sha256.Sum256(d.content)
		d.Hash = hex.EncodeToString(sum[:])
	}
	return nil
}

// checkStartForm checks the form of the start event: its fields are start variables, so
// they must be properties of the input schema if there is one, and defaults can't use
// expressions (there is no instance yet).
func (d *Definition) checkStartForm(e *Element, f *form.Form, p *problems) {
	var props map[string]any
	if d.Input != nil {
		props, _ = d.Input["properties"].(map[string]any)
	}
	for _, fe := range f.Elements {
		if !fe.HasValue() {
			continue
		}
		if d.Input != nil {
			if _, ok := props[fe.Name]; !ok {
				p.add(e, "form %s: field %s is not a property of the input schema", f.Name, fe.Name)
			}
		}
		if s, ok := fe.Default.(string); ok && strings.Contains(s, "${") {
			p.add(e, "form %s: %s: default: a start form can't use expressions", f.Name, fe.Name)
		}
	}
	if d.Input != nil {
		var missing []string
		for _, r := range required(d.Input) {
			if _, ok := f.Element(r); !ok {
				missing = append(missing, r)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			p.add(e, "form %s: the required start variables %s have no field", f.Name, strings.Join(missing, ", "))
		}
	}
}

func required(schema map[string]any) []string {
	var out []string
	if l, ok := schema["required"].([]any); ok {
		for _, r := range l {
			if s, ok := r.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// workflowContent returns the content of the workflow file itself.
func (d *Definition) workflowContent() []byte {
	if b, ok := parseBundle(d.content); ok {
		return []byte(b.Workflow)
	}
	return d.content
}

func parseBundle(content []byte) (bundle, bool) {
	var b bundle
	if !bytes.HasPrefix(content, []byte(bundleMagic)) {
		return b, false
	}
	if err := json.Unmarshal(content[len(bundleMagic):], &b); err != nil {
		return b, false
	}
	return b, true
}

// ParseVersion parses the stored content of a version: a workflow file, or a bundle of a
// workflow file and its forms.
func ParseVersion(name string, content []byte) (*Definition, error) {
	if !bytes.HasPrefix(content, []byte(bundleMagic)) {
		return Parse(name, content)
	}
	b, ok := parseBundle(content)
	if !ok {
		return nil, errors.New("invalid bundle of a workflow and its forms")
	}
	d, err := Parse(name, []byte(b.Workflow))
	if err != nil {
		return nil, err
	}
	forms := map[string]*form.Form{}
	for fname, src := range b.Forms {
		f, err := form.Parse(fname, []byte(src))
		if err != nil {
			return nil, fmt.Errorf("form %s: %w", fname, err)
		}
		forms[fname] = f
	}
	if err := d.attachForms(forms); err != nil {
		return nil, err
	}
	return d, nil
}

// FormSourceErrors checks the data sources a form names: they must exist with exactly the
// parameters it gives them.
func FormSourceErrors(f *form.Form, specs []formsource.Spec) []error {
	var errs []error
	for _, fe := range f.Elements {
		if fe.Items == nil || fe.Items.Source == "" {
			continue
		}
		i := slices.IndexFunc(specs, func(s formsource.Spec) bool { return s.Name == fe.Items.Source })
		if i < 0 {
			errs = append(errs, fmt.Errorf("form %s: %s: the data source %s doesn't exist", f.Name, fe.Name, fe.Items.Source))
			continue
		}
		if err := specs[i].CheckParams(slices.Collect(maps.Keys(fe.Items.Params))); err != nil {
			errs = append(errs, fmt.Errorf("form %s: %s: %w", f.Name, fe.Name, err))
		}
	}
	return errs
}

// CheckSources checks the data sources of the forms of the definitions (after CheckForms):
// each must be one of specs, with exactly its parameters. Definitions with errors are left
// out.
func CheckSources(defs []*Definition, specs []formsource.Spec) ([]*Definition, []error) {
	var (
		kept []*Definition
		errs []error
	)
	for _, d := range defs {
		var p []error
		for _, name := range slices.Sorted(maps.Keys(d.forms)) {
			p = append(p, FormSourceErrors(d.forms[name], specs)...)
		}
		if len(p) > 0 {
			where := d.File
			if where == "" {
				where = d.Name
			}
			errs = append(errs, fmt.Errorf("%s: %w", where, errors.Join(p...)))
			continue
		}
		kept = append(kept, d)
	}
	return kept, errs
}
