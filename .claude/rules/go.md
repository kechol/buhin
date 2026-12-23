---
paths:
  - "**/*.go"
  - "go.mod"
---

# Go code

The repository-wide rules (spec first, decisions, glossary, commit format) are in `AGENTS.md`. This file
adds how the Go code is organized, so a change lands in the same place and shape as the existing code.

## Where code goes

Each package has one job, listed in spec §3.1 and in its `doc.go`. Put new code in the package whose job
it is, not where it is first needed.

| Package | Owns | Never does |
| --- | --- | --- |
| `cmd/buhin` | Commands, flags, confirmations, parallel runs, output order, exit codes | Collection or judgment logic |
| `internal/config` | Initial values (`defaults.go`), file locations (`paths.go`), the configuration file and `BUHIN_*` variables | Anything else |
| `internal/collect` | Every request to a target (HTTP, DNS, TLS, assets, browser, probes) and turning responses into evidence | Judging |
| `internal/evidence` | Evidence IDs, merging, redaction, reading and writing bundles | Network access |
| `internal/rules` | Loading, validating, patching and packing rules; `rules.Slug` and `rules.SchemaID` | Matching |
| `internal/detect` | Matching, relation resolution, confidence | Network access, output |
| `internal/ai` | Selecting unexplained evidence, LLM providers, validating claims, proposals | Changing rule-based detections |
| `internal/report` | Text and JSON output, diff | Judging |
| `internal/scan` | The pipeline of one target, wiring the packages above | Output formatting |
| `internal/mcp` | The MCP server; it receives the scan function from `cmd/buhin` | Importing `internal/scan` |

Imports point down this order and never back: `config` ← `evidence` ← `collect`; `schema` ← `rules` ←
`detect` ← `report` ← `ai` ← `scan` ← `cmd/buhin`. `internal/rules/wappalyzer` (the converter) sits above
`detect`, and `internal/mcp` imports no other `internal` package.
Check with `go list -f '{{.ImportPath}}: {{.Imports}}' ./internal/...` after adding an import. The spec
§3.1 diagram shows the same structure; update it when a package or an external connection is added.

There is no public library API: new packages go under `internal/`.

## Values and settings

- A number the spec marks "initial value" is a constant in `internal/config/defaults.go`, under a comment
  that names its spec section (`// §4.2 common limits.`). Change the spec and the constant in one commit.
- An open question in spec §12 gets a provisional value and `TODO(spec§12)` where it is used.
- Environment variables are read only in `internal/config` (and `NO_COLOR` / `$VISUAL` / `$EDITOR` in
  `cmd/buhin`; proxy variables through `http.ProxyFromEnvironment` in `internal/collect`). Paths come from `config` helpers so that `XDG_*` is respected.
- An identifier spelled in the spec (a selector, a JSON field, a schema name) is defined once and reused:
  `rules.SchemaID`, `rules.Slug`, the selector tables in `internal/detect`.

## Output, errors and warnings

- Code under `internal/` never writes to `os.Stdout` or `os.Stderr`. Results go to the writer
  `cmd/buhin` passes in; notices go to the notice writer passed in.
- A problem that does not stop a target is appended to the `Warnings` of the step's result and ends up in
  the result's `warnings`. Return an error only when the step cannot produce anything.
- Wrap errors with `%w`; a short lowercase prefix names the step when the caller cannot tell
  (`fmt.Errorf("pack: %w", err)`).
- In `cmd/buhin`, a usage problem returns `usageError(...)` (exit 2); `exitPartial` (exit 1) is for targets
  that were `blocked` or failed. Only `main` calls `os.Exit`; everything else returns through `run`.
- go-rod: never call functions starting with `Must`; use the variants that return errors (spec §4.4).

## Network and secrets

- Every request to a target or its assets goes through `collect.Fetcher`, which checks destinations, applies
  the per-host limits and sends `-H` values only to the target's origin. Never use `http.DefaultClient`,
  `http.Get` or a new `http.Client` for target traffic. The browser reaches the network only through
  buhin's proxy.
- Anything recorded as evidence is redacted by `internal/evidence` before matching, saving or sending to an
  LLM. A new kind of evidence that can carry a secret must be covered by the redaction tests.
- API keys are read from the variable named by `api_key_env` and never logged, printed or cached.

## Dependencies

A new module needs, before any code uses it: a `Proposed` line in `docs/decisions.md` (accepted before
use), a license compatible with GPL-3.0, and its copyright notice in `NOTICE`. `NOTICE` covers every
module compiled into the binary, indirect ones included:
`go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}' ./cmd/buhin | sort -u` lists them. Prefer the standard
library and the modules already in `go.mod` (spec §11.1). Never copy code from GPL projects such as
WhatWeb or wappalyzer-next.

## Comments and files

- Every Go file starts with `// SPDX-License-Identifier: GPL-3.0-only`, then a blank line
  (`scripts/check-spdx.sh`).
- Each package has a `// Package ...` comment in `doc.go` (or the main file) saying what it owns.
- Comments give the reason or constraint, and cite the spec section that requires it (`spec §5.3`) instead
  of restating the spec. No history ("used to", "fixed").

## Changes that touch several places

Adding a selector:

1. Spec §5.2 (and §7.2 for its default weight, §7.1 if it is a whole-body selector).
2. `schema/rule.v1.schema.json`: the selector enum, and its description at the same position in
   `enumDescriptions`.
3. `internal/detect/engine.go`: the selector's mode; `internal/detect/judge.go`: its default weight, from a
   constant in `internal/config/defaults.go`; `internal/detect/exclusions.go` if it is whole-body.
4. `internal/collect`: produce the evidence, with tests.
5. `internal/ai/propose.go` if a bundle keeps it as matched evidence; the Wappalyzer converter if an
   upstream field maps to it.
6. `go test ./cmd/buhin -run TestRuleReference -update` to regenerate `docs/rule-reference.md`, and
   `docs/rules.md` if rule authors will commonly use it.

Adding a command or flag: see `.claude/rules/cli.md`. Changing the result or rule format: update spec §9.1 or
§6 and the matching schema in `schema/` (a new rule field gets a `description`, and
`docs/rule-reference.md` is regenerated); the bundle format: spec §5.4 and `evidence.BundleSchema`. Then
regenerate the golden results (`.claude/rules/tests.md`).
