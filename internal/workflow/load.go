// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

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

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"

	"github.com/joernott/dcdash/internal/action"
	"github.com/joernott/dcdash/internal/formsource"
	"github.com/joernott/dcdash/internal/workflow/form"
)

// maxFileSize limits a workflow file.
const maxFileSize = 256 << 10

// Extensions of workflow files. JSON is read by the YAML decoder, which accepts it.
var extensions = []string{".yaml", ".json"}

// namePattern is the pattern of workflow names, the file names without extension.
var namePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

// ValidName reports whether s is a valid workflow name.
func ValidName(s string) bool { return namePattern.MatchString(s) }

// Load reads the workflow files of dir and the forms of formsDir. Invalid files are
// skipped and returned as errors, also workflows that use a form that doesn't exist, a
// data source that isn't one of sources, an action that cat doesn't know or call a
// workflow that doesn't exist. A missing directory is no error.
func Load(dir, formsDir string, cat action.Catalog, sources []formsource.Spec) ([]*Definition, []error) {
	paths, err := Files(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{fmt.Errorf("workflows: %w", err)}
	}
	defs, errs := LoadFiles(paths)
	forms, formErrs := form.Load(formsDir)
	defs, checkErrs := CheckForms(defs, forms)
	defs, sourceErrs := CheckSources(defs, sources)
	defs, actionErrs := CheckActions(defs, cat)
	defs, callErrs := CheckCalls(defs, true)
	return defs, slices.Concat(errs, formErrs, checkErrs, sourceErrs, actionErrs, callErrs)
}

// CheckActions checks the actions of the service tasks against a catalog: they must exist,
// polled actions must be idempotent, and a task a throw event compensates must have a
// compensation task or an action with an undo action. Definitions with errors are left out.
func CheckActions(defs []*Definition, cat action.Catalog) ([]*Definition, []error) {
	var (
		kept []*Definition
		errs []error
	)
	for _, d := range defs {
		var p problems
		for i := range d.Elements {
			e := &d.Elements[i]
			if e.Type == TypeThrowEvent && e.Task != "" {
				t := d.byID[e.Task]
				if spec, ok := cat.Spec(t.Action); ok && spec.Undo == "" && t.Compensation == "" {
					p.add(e, "task: %s has no compensation task and %s no undo action", t.ID, t.Action)
				}
			}
			if e.Type != TypeServiceTask {
				continue
			}
			spec, ok := cat.Spec(e.Action)
			switch {
			case !ok:
				p.add(e, "action: %s doesn't exist", e.Action)
			case e.Poll != nil && !spec.Idempotent:
				p.add(e, "poll: %s can't be repeated safely, so it can't be polled", e.Action)
			}
		}
		if len(p) > 0 {
			errs = append(errs, fmt.Errorf("%s: %w", d.File, errors.Join(p...)))
			continue
		}
		kept = append(kept, d)
	}
	return kept, errs
}

// Files lists the workflow files of dir: *.yaml and *.json, not hidden, not in
// subdirectories.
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

// LoadFiles reads workflow files, sorted by name. Invalid files and a second file with the
// same name are skipped and returned as errors naming the file.
func LoadFiles(paths []string) ([]*Definition, []error) {
	var (
		out  []*Definition
		errs []error
	)
	for _, path := range paths {
		d, err := LoadFile(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if i := slices.IndexFunc(out, func(o *Definition) bool { return o.Name == d.Name }); i >= 0 {
			errs = append(errs, fmt.Errorf("%s: the workflow %q is already defined by %s", path, d.Name, out[i].File))
			continue
		}
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b *Definition) int { return strings.Compare(a.Name, b.Name) })
	return out, errs
}

// LoadFile reads and checks one workflow file. Errors name the file.
func LoadFile(path string) (*Definition, error) {
	d, err := loadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}

func loadFile(path string) (*Definition, error) {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	if !slices.Contains(extensions, ext) {
		return nil, errors.New("the file name must end in .yaml or .json")
	}
	f, err := os.Open(path) // #nosec G304 -- a workflow file named by the configuration or the CLI
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	d, err := Parse(strings.TrimSuffix(base, ext), data)
	if err != nil {
		return nil, err
	}
	d.File, d.ModTime = path, info.ModTime()
	return d, nil
}

// Parse decodes and checks the content of a workflow file named name.
func Parse(name string, data []byte) (*Definition, error) {
	if !ValidName(name) {
		return nil, errors.New("the file name must be <name>.yaml or <name>.json; names have lower-case letters, digits and '-' (at most 64)")
	}
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("file too large (at most %d KiB)", maxFileSize>>10)
	}
	d := &Definition{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(d); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the file is empty")
		}
		return nil, cleanYAMLError(err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("only one document per file")
	}
	setLines(d, data)
	sum := sha256.Sum256(data)
	d.Name, d.Hash, d.content = name, hex.EncodeToString(sum[:]), bytes.Clone(data)
	if err := d.validate(); err != nil {
		return nil, err
	}
	return d, nil
}

// typeNames are the Go type names in the decoder's messages, replaced by what they are in
// the file.
var typeNames = strings.NewReplacer(
	"in type workflow.Definition", "at the top level",
	"in type workflow.Element", "in an element",
	"in type workflow.Flow", "in a flow",
	"in type workflow.Trigger", "in a trigger",
)

func cleanYAMLError(err error) error {
	return errors.New(strings.TrimPrefix(typeNames.Replace(err.Error()), "yaml: "))
}

// setLines records the line of each element and trigger, which the decoder into structs doesn't keep.
func setLines(d *Definition, data []byte) {
	var root yaml.Node
	if yaml.Unmarshal(data, &root) != nil || len(root.Content) == 0 {
		return
	}
	doc := root.Content[0]
	for i := 0; i+1 < len(doc.Content); i += 2 {
		switch doc.Content[i].Value {
		case "elements":
			for j, n := range doc.Content[i+1].Content {
				if j < len(d.Elements) {
					d.Elements[j].Line = n.Line
				}
			}
		case "triggers":
			for j, n := range doc.Content[i+1].Content {
				if j < len(d.Triggers) {
					d.Triggers[j].Line = n.Line
				}
			}
		}
	}
}

// CheckCalls checks that the workflows called by call activities exist. With drop, a
// workflow that calls a missing one is removed (until no such call is left) and reported
// as an error; without, the calls are only reported and all definitions are returned.
func CheckCalls(defs []*Definition, drop bool) ([]*Definition, []error) {
	var errs []error
	for {
		known := map[string]bool{}
		for _, d := range defs {
			known[d.Name] = true
		}
		var kept []*Definition
		for _, d := range defs {
			var missing []string
			for _, e := range d.Elements {
				if e.Type == TypeCallActivity && !known[e.Workflow] && !slices.Contains(missing, e.Workflow) {
					missing = append(missing, e.Workflow)
				}
			}
			if len(missing) > 0 {
				errs = append(errs, fmt.Errorf("%s: calls the workflow %s, which doesn't exist or is invalid",
					d.File, strings.Join(missing, ", ")))
				if drop {
					continue
				}
			}
			kept = append(kept, d)
		}
		if !drop || len(kept) == len(defs) {
			return kept, errs
		}
		defs = kept
	}
}

// compileSchema compiles a JSON Schema of a workflow file. It must describe an object.
// References ($ref) can only point into the schema itself: a loader that refuses every URL
// keeps a workflow file from reading other files or URLs.
func compileSchema(schema map[string]any) (*jsonschema.Schema, error) {
	if schema["type"] != "object" {
		return nil, errors.New(`the schema must have "type: object"`)
	}
	// Decode it like JSON, so that numbers have the types the compiler expects.
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	const loc = "dcdash:workflow-input.json"
	c := jsonschema.NewCompiler()
	c.UseLoader(noLoader{})
	if err := c.AddResource(loc, doc); err != nil {
		return nil, err
	}
	return c.Compile(loc)
}

type noLoader struct{}

func (noLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("%s: references to other files or URLs are not allowed", url)
}

// CheckWebhooks checks that the webhooks of the triggers are configured (task 27.4).
// Definitions with errors are left out.
func CheckWebhooks(defs []*Definition, webhooks []string) ([]*Definition, []error) {
	var (
		kept []*Definition
		errs []error
	)
	for _, d := range defs {
		ok := true
		for _, t := range d.Triggers {
			if t.Webhook != "" && !slices.Contains(webhooks, t.Webhook) {
				errs = append(errs, fmt.Errorf("%s: line %d: webhook: %q isn't configured in workflows.webhooks", d.File, t.Line, t.Webhook))
				ok = false
			}
		}
		if ok {
			kept = append(kept, d)
		}
	}
	return kept, errs
}

// CheckRunAs checks that the role of run_as is one of roles, the configured roles (task
// 27.1). Definitions with errors are left out.
func CheckRunAs(defs []*Definition, roles []string) ([]*Definition, []error) {
	var (
		kept []*Definition
		errs []error
	)
	for _, d := range defs {
		if d.RunAs != "" && !slices.Contains(roles, d.RunAs) {
			errs = append(errs, fmt.Errorf("%s: run_as: the role %q isn't configured", d.File, d.RunAs))
			continue
		}
		kept = append(kept, d)
	}
	return kept, errs
}
