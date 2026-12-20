// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/kechol/buhin/schema"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

var operators = []string{"exists", "equals", "one_of", "prefix", "suffix", "contains", "regex"}

var ruleSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema.RuleV1))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("urn:buhin:schema:rule.v1", doc); err != nil {
		return nil, err
	}
	return c.Compile("urn:buhin:schema:rule.v1")
})

// ParseYAML reads one rule or patch from the strict YAML subset and checks
// it against the schema. file is used in error messages only.
func ParseYAML(file string, data []byte) (*Rule, error) {
	r, _, err := parseYAML(file, data)
	return r, err
}

func parseYAML(file string, data []byte) (*Rule, func([]string) *yaml.Node, error) {
	root, err := parseStrictYAML(file, data)
	if err != nil {
		return nil, nil, err
	}
	if err := checkOperators(file, root); err != nil {
		return nil, nil, err
	}
	v, err := toValue(file, root)
	if err != nil {
		return nil, nil, err
	}
	at := func(path []string) *yaml.Node { return nodeAt(root, path) }
	r, err := decode(file, v, at)
	return r, at, err
}

// ParseJSON reads one rule in the JSON form used for machine exchange (AI
// proposals, the converter's output).
func ParseJSON(file string, data []byte) (*Rule, error) {
	var v any
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return nil, &Error{File: file, Msg: err.Error()}
	}
	return decode(file, v, func([]string) *yaml.Node { return nil })
}

func decode(file string, v any, at func([]string) *yaml.Node) (*Rule, error) {
	sch, err := ruleSchema()
	if err != nil {
		return nil, fmt.Errorf("rule schema: %w", err)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, &Error{File: file, Msg: err.Error()}
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, &Error{File: file, Msg: err.Error()}
	}
	if err := sch.Validate(inst); err != nil {
		var ve *jsonschema.ValidationError
		if !errors.As(err, &ve) {
			return nil, &Error{File: file, Msg: err.Error()}
		}
		return nil, schemaErrors(file, ve, at)
	}
	var r Rule
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return nil, &Error{File: file, Msg: err.Error()}
	}
	if err := checkSignalIDs(file, &r, at); err != nil {
		return nil, err
	}
	return &r, nil
}

var printer = message.NewPrinter(language.English)

// schemaErrors turns the leaves of a validation error into positioned
// errors, sorted by position.
func schemaErrors(file string, ve *jsonschema.ValidationError, at func([]string) *yaml.Node) error {
	var out []*Error
	seen := map[string]bool{}
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) > 0 {
			for _, c := range e.Causes {
				walk(c)
			}
			return
		}
		loc := "/" + strings.Join(e.InstanceLocation, "/")
		msg := fmt.Sprintf("at %s: %s", loc, e.ErrorKind.LocalizedString(printer))
		if seen[msg] {
			return
		}
		seen[msg] = true
		out = append(out, errAt(file, at(e.InstanceLocation), "%s", msg))
	}
	walk(ve)
	slices.SortStableFunc(out, func(a, b *Error) int { return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Col, b.Col)) })
	errs := make([]error, len(out))
	for i, e := range out {
		errs[i] = e
	}
	return errors.Join(errs...)
}

// checkOperators reports signals without exactly one operator before schema
// validation, whose oneOf message would not name the operators.
func checkOperators(file string, root *yaml.Node) error {
	var errs []error
	var signal func(n *yaml.Node)
	signal = func(n *yaml.Node) {
		if n.Kind != yaml.MappingNode {
			return
		}
		var found []string
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if k == "all" {
				for _, c := range n.Content[i+1].Content {
					signal(c)
				}
				return
			}
			if slices.Contains(operators, k) {
				found = append(found, k)
			}
		}
		switch len(found) {
		case 1:
		case 0:
			errs = append(errs, errAt(file, n, "signal has no operator (one of %s)", strings.Join(operators, ", ")))
		default:
			errs = append(errs, errAt(file, n, "signal has %d operators (%s); use exactly one", len(found), strings.Join(found, ", ")))
		}
	}
	for _, path := range [][]string{{"detect", "any"}, {"detect", "none"}, {"patch", "add"}} {
		n := nodeAt(root, path)
		if n.Kind != yaml.SequenceNode || n == root {
			continue
		}
		for _, item := range n.Content {
			signal(item)
		}
	}
	return errors.Join(errs...)
}

// checkSignalIDs requires an ID on every signal and group outside all
// groups, unique within the rule.
func checkSignalIDs(file string, r *Rule, at func([]string) *yaml.Node) error {
	seen := map[string]bool{}
	var errs []error
	check := func(list []Signal, path ...string) {
		for i, s := range list {
			p := append(slices.Clone(path), fmt.Sprint(i))
			if s.ID == "" {
				errs = append(errs, errAt(file, at(p), "signal needs an id"))
			} else if seen[s.ID] {
				errs = append(errs, errAt(file, at(p), "duplicate signal id %q", s.ID))
			}
			seen[s.ID] = true
			for j, inner := range s.All {
				if inner.ID == "" {
					continue
				}
				if seen[inner.ID] {
					errs = append(errs, errAt(file, at(append(p, "all", fmt.Sprint(j))), "duplicate signal id %q", inner.ID))
				}
				seen[inner.ID] = true
			}
		}
	}
	if r.Detect != nil {
		check(r.Detect.Any, "detect", "any")
		check(r.Detect.None, "detect", "none")
	}
	if r.Patch != nil {
		check(r.Patch.Add, "patch", "add")
	}
	return errors.Join(errs...)
}

// LoadFile reads a rule file and checks that its id matches the file name
// and that its categories exist. A nil cats skips the category check.
func LoadFile(path string, cats Categories) (*Rule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r, at, err := parseYAML(path, data)
	if err != nil {
		return nil, err
	}
	if want := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)); r.ID != want {
		return nil, errAt(path, at([]string{"id"}), "id %q does not match the file name %q", r.ID, want)
	}
	if cats != nil {
		if err := cats.check(path, r, at); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// LoadDir reads every *.yaml file under dir, in lexical order. It returns the
// rules that loaded and the errors of the others.
func LoadDir(dir string, cats Categories) ([]*Rule, error) {
	var out []*Rule
	var errs []error
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".yaml" {
			return nil
		}
		r, err := LoadFile(path, cats)
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		out = append(out, r)
		return nil
	})
	if err != nil {
		errs = append(errs, err)
	}
	return out, errors.Join(errs...)
}
