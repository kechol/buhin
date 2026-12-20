// SPDX-License-Identifier: GPL-3.0-only

package rules

import (
	"bytes"
	"encoding/json"
	"slices"

	"go.yaml.in/yaml/v3"
)

// quotedKeys hold patterns and versions, which the canonical form always
// writes in single quotes (spec §6.1).
var quotedKeys = []string{"equals", "one_of", "prefix", "suffix", "contains", "regex", "version", "version_map", "select", "cpe", "verified"}

// flowKeys hold short lists and objects written on one line.
var flowKeys = []string{"categories", "requires", "requires_category", "excludes", "pricing", "disable", "expect"}

// Format writes r in the canonical form: keys in schema order, two-space
// indentation, patterns and versions single-quoted.
func Format(r *Rule) ([]byte, error) {
	j, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(j, &doc); err != nil {
		return nil, err
	}
	style(doc.Content[0], "")
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc.Content[0]); err != nil {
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
