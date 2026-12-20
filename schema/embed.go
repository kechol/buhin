// SPDX-License-Identifier: GPL-3.0-only

// Package schema embeds the JSON Schemas of the rule and result formats so
// the binary validates against the same files that are published.
package schema

import _ "embed"

// RuleV1 is rule.v1.schema.json.
//
//go:embed rule.v1.schema.json
var RuleV1 []byte

// ResultV1 is result.v1.schema.json.
//
//go:embed result.v1.schema.json
var ResultV1 []byte
