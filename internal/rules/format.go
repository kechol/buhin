// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// quotedKeys hold patterns and versions, which the canonical form always
// writes in single quotes (spec §6.1).
var quotedKeys = []string{"equals", "one_of", "prefix", "suffix", "contains", "regex", "version", "version_map", "value", "select", "cpe", "verified"}

// flowKeys hold short lists and objects written on one line.
var flowKeys = []string{"categories", "requires", "requires_category", "excludes", "pricing", "disable", "expect", "identifier"}

// Format writes r in the canonical form: keys in schema order, two-space
// indentation, patterns and versions single-quoted.
func Format(r *Rule) ([]byte, error) {
	j, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(escapeForYAML(j), &doc); err != nil {
		return nil, err
	}
	style(doc.Content[0], "")
	return encodeNode(doc.Content[0])
}

// escapeForYAML writes as \u escapes the characters that encoding/json
// leaves raw but the YAML reader rejects (DEL, C1 controls, U+FFFE, U+FFFF)
// or reads as a line break (NEL). Raw, they make Format fail or change the
// value; escaped, they survive inside JSON strings, the only place they occur.
func escapeForYAML(j []byte) []byte {
	var b bytes.Buffer
	for _, r := range string(j) {
		if r >= 0x7f && r <= 0x9f || r == 0xfffe || r == 0xffff {
			fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.Bytes()
}

func encodeNode(n *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(n); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// style resets the JSON styles of n and sets the canonical ones; key is
// the mapping key n is the value of.
func style(n *yaml.Node, key string) {
	n.Style = 0
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag == "!!str" && slices.Contains(quotedKeys, key) {
			n.Style = yaml.SingleQuotedStyle
		}
	case yaml.SequenceNode:
		if slices.Contains(flowKeys, key) {
			n.Style = yaml.FlowStyle
		}
		for _, c := range n.Content {
			style(c, key)
		}
		if key == "implies" {
			for _, c := range n.Content {
				c.Style = yaml.FlowStyle
			}
		}
	case yaml.MappingNode:
		if slices.Contains(flowKeys, key) {
			n.Style = yaml.FlowStyle
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			n.Content[i].Style = 0
			child := n.Content[i].Value
			if key == "version_map" {
				child = "version_map"
				n.Content[i].Style = yaml.SingleQuotedStyle
			}
			style(n.Content[i+1], child)
		}
	}
}

// FormatFile rewrites a rule file in the canonical form of Format and keeps
// its comments, attached by their position in the document (mapping keys
// and sequence indexes).
func FormatFile(file string, data []byte) ([]byte, error) {
	r, err := ParseYAML(file, data)
	if err != nil {
		return nil, err
	}
	canon, err := Format(r)
	if err != nil {
		return nil, err
	}
	orig, err := parseStrictYAML(file, data)
	if err != nil {
		return nil, err
	}
	comments := map[string][3]string{}
	collectComments(orig, "", comments)
	if len(comments) == 0 {
		return canon, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(canon, &doc); err != nil {
		return nil, err
	}
	applyComments(doc.Content[0], "", comments)
	return encodeNode(doc.Content[0])
}

func nodeComments(n *yaml.Node) [3]string {
	return [3]string{n.HeadComment, n.LineComment, n.FootComment}
}

func setComments(n *yaml.Node, c [3]string) {
	n.HeadComment, n.LineComment, n.FootComment = c[0], c[1], c[2]
}

// collectComments records the comments of n and its descendants by path;
// a mapping key's own comments are stored under path + "#key".
func collectComments(n *yaml.Node, path string, out map[string][3]string) {
	if c := nodeComments(n); c != ([3]string{}) {
		out[path] = c
	}
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			p := path + "/" + n.Content[i].Value
			if c := nodeComments(n.Content[i]); c != ([3]string{}) {
				out[p+"#key"] = c
			}
			collectComments(n.Content[i+1], p, out)
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			collectComments(c, path+"/"+strconv.Itoa(i), out)
		}
	}
}

func applyComments(n *yaml.Node, path string, in map[string][3]string) {
	if c, ok := in[path]; ok {
		setComments(n, c)
	}
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			p := path + "/" + n.Content[i].Value
			if c, ok := in[p+"#key"]; ok {
				setComments(n.Content[i], c)
			}
			applyComments(n.Content[i+1], p, in)
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			applyComments(c, path+"/"+strconv.Itoa(i), in)
		}
	}
}
