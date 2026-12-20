// SPDX-License-Identifier: GPL-3.0-only

// Package rulepack embeds the rule pack built from this directory with
// `buhin rules build rules --out rules/pack.json.gz`.
package rulepack

import _ "embed"

// Pack is the embedded pack (spec §6.6).
//
//go:embed pack.json.gz
var Pack []byte
