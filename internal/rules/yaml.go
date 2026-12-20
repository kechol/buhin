// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Error is a problem in a rule file with its position.
type Error struct {
	File string
	Line int
	Col  int
	Msg  string
}

func (e *Error) Error() string {
	if e.Line == 0 {
		return fmt.Sprintf("%s: %s", e.File, e.Msg)
	}
	return fmt.Sprintf("%s:%d:%d: %s", e.File, e.Line, e.Col, e.Msg)
}

func errAt(file string, n *yaml.Node, format string, args ...any) *Error {
	e := &Error{File: file, Msg: fmt.Sprintf(format, args...)}
	if n != nil {
		e.Line, e.Col = n.Line, n.Column
	}
	return e
}

// parseStrictYAML parses one YAML document of the strict subset of spec
// §6.1: YAML 1.2 core schema only, no anchors, aliases, tags, multiple
// documents or duplicate keys.
func parseStrictYAML(file string, data []byte) (*yaml.Node, error) {
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, &Error{File: file, Msg: "empty document"}
		}
		return nil, yamlError(file, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err == nil {
		return nil, errAt(file, &extra, "multiple documents are not allowed")
	} else if !errors.Is(err, io.EOF) {
		return nil, yamlError(file, err)
	}
	if len(doc.Content) != 1 {
		return nil, &Error{File: file, Msg: "empty document"}
	}
	root := doc.Content[0]
	if err := checkStrict(file, root); err != nil {
		return nil, err
	}
	return root, nil
}

func yamlError(file string, err error) error {
	msg := strings.TrimPrefix(err.Error(), "yaml: ")
	if rest, ok := strings.CutPrefix(msg, "line "); ok {
		if num, tail, ok := strings.Cut(rest, ": "); ok {
			if line, err := strconv.Atoi(num); err == nil {
				return &Error{File: file, Line: line, Col: 1, Msg: tail}
			}
		}
	}
	return &Error{File: file, Msg: msg}
}

func checkStrict(file string, n *yaml.Node) error {
	if n.Anchor != "" {
		return errAt(file, n, "anchors are not allowed")
	}
	if n.Kind == yaml.AliasNode {
		return errAt(file, n, "aliases are not allowed")
	}
	if n.Style&yaml.TaggedStyle != 0 {
		return errAt(file, n, "tags are not allowed")
	}
	if n.Kind == yaml.MappingNode {
		seen := make(map[string]bool, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
				return errAt(file, k, "keys must be strings")
			}
			if seen[k.Value] {
				return errAt(file, k, "duplicate key %q", k.Value)
			}
			seen[k.Value] = true
		}
	}
	for _, c := range n.Content {
		if err := checkStrict(file, c); err != nil {
			return err
		}
	}
	return nil
}

// toValue converts a node to plain Go values for JSON Schema validation.
func toValue(file string, n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.MappingNode:
		m := make(map[string]any, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			v, err := toValue(file, n.Content[i+1])
			if err != nil {
				return nil, err
			}
			m[n.Content[i].Value] = v
		}
		return m, nil
	case yaml.SequenceNode:
		s := make([]any, len(n.Content))
		for i, c := range n.Content {
			v, err := toValue(file, c)
			if err != nil {
				return nil, err
			}
			s[i] = v
		}
		return s, nil
	default:
		var v any
		if err := n.Decode(&v); err != nil {
			return nil, errAt(file, n, "%v", err)
		}
		return v, nil
	}
}

// nodeAt follows a JSON pointer (already split) through the node tree and
// returns the deepest node reached.
func nodeAt(n *yaml.Node, path []string) *yaml.Node {
	for _, p := range path {
		switch n.Kind {
		case yaml.MappingNode:
			next := (*yaml.Node)(nil)
			for i := 0; i < len(n.Content); i += 2 {
				if n.Content[i].Value == p {
					next = n.Content[i+1]
					break
				}
			}
			if next == nil {
				return n
			}
			n = next
		case yaml.SequenceNode:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(n.Content) {
				return n
			}
			n = n.Content[i]
		default:
			return n
		}
	}
	return n
}
