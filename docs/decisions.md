# Decisions

> **Rules** (read before editing)
> - One decision per line: `- **D-NNN** (YYYY-MM-DD, Status) decision`. **Append only, at the end**
> - The status is `Proposed`, `Accepted` or `Superseded by D-NNN`. Append as `Proposed` and change it to `Accepted` once approved
> - Never rewrite or delete an existing line. Only the status may change
> - To overturn a decision, append a new line and change the old line's status to `Superseded by D-NNN`
> - Numbers are consecutive from D-001 with no gaps. Never renumber
> - **Don't write reasons, rejected options or impact.** Put them in the commit message with a `Decision: D-NNN` trailer,
>   and look up the history with `git log --grep='Decision: D-NNN'`
> - Write: choices of language, framework, database and external services / the shape of public APIs and the data model / authentication and authorization /
>   error handling and retry policy / directory layout principles / **options deliberately not adopted**
> - Don't write: variable names / changes confined to one file that can be reverted at any time / patch version updates
>
> **Split signals** (if any applies, split into `docs/decisions/`; the procedure is in AGENTS.md):
> more than 200 decisions / more than 1000 lines excluding the rules / more than 20 superseded decisions

---

- **D-001** (2026-12-21, Accepted) Implement buhin in Go and ship it as a single binary
- **D-002** (2026-12-21, Accepted) License both the code and the rules under GPL-3.0 (the `-only` / `-or-later` qualifier is not decided yet)
- **D-003** (2026-12-21, Accepted) Judge by deterministic rule matching; use generative AI only with `--ai`, and only for evidence the rules could not explain
- **D-004** (2026-12-21, Accepted) By default, never go beyond an ordinary visit; JavaScript rendering, unreferenced paths and sending data to an LLM require `--render`, `--active` and `--ai`
- **D-005** (2026-12-21, Accepted) JSON is the canonical output; provide no filtering or format-conversion options
- **D-006** (2026-12-21, Accepted) Rule format `buhin.rule/v1`: one YAML file per technology
- **D-007** (2026-12-21, Accepted) Don't depend on wappalyzergo; implement the matching engine in-house
- **D-008** (2026-12-21, Accepted) Import only rule data from webappanalyzer, through a converter; never copy GPL code
- **D-009** (2026-12-21, Accepted) Limit dependencies to licenses compatible with GPL-3.0
- **D-010** (2026-12-21, Accepted) Place config, data and cache files according to the XDG Base Directory specification
- **D-011** (2026-12-21, Accepted) Regular tests never access real sites; use `httptest` servers and local test pages
- **D-012** (2026-12-21, Accepted) Use `github.com/kechol/buhin` as the Go module path
- **D-013** (2026-12-21, Accepted) License buhin and its rules as `GPL-3.0-only`
- **D-014** (2026-12-21, Accepted) Adopt spf13/cobra, dlclark/regexp2, golang.org/x/net, andybalholm/cascadia, go.yaml.in/yaml/v3, santhosh-tekuri/jsonschema/v6, miekg/dns, go-rod/rod, hdm/jarm-go, anthropics/anthropic-sdk-go and modelcontextprotocol/go-sdk; do not adopt projectdiscovery/cdncheck
- **D-015** (2026-12-21, Accepted) Allow a rule without `detect`; such a rule is detected only through `relations.implies` of other rules
- **D-016** (2026-12-21, Accepted) Depend directly on golang.org/x/text, which santhosh-tekuri/jsonschema/v6 already requires, to render schema validation messages
- **D-017** (2026-12-21, Accepted) Add an optional `identifier: {type, value}` to signals, where `value` is a template like `version`, to fill `identifiers` in results
- **D-018** (2026-12-21, Accepted) A bundle manifest records only the collection flags `render` and `active`; a result has the `ai` flag only when AI judged it in that run
- **D-019** (2026-12-21, Accepted) Keep the pipeline of one target (rule loading, collection, probes, bundle, judgment) in `internal/scan` and the AI step in `internal/ai`; `cmd/buhin` keeps only the command line
- **D-020** (2026-12-21, Accepted) Release everything implemented for v0.1–v0.3 as the first release, v0.1.0, after one evaluation; v0.2 and v0.3 are not released separately
- **D-021** (2026-12-21, Accepted) Build the evaluation ground truth with WhatWeb, nuclei's technology templates and webanalyze run locally, one vote per lineage, present when two agree; do not use BuiltWith or the Wappalyzer service
- **D-022** (2026-12-21, Accepted) With `--render`, record response headers only of first-party requests; third-party responses keep only their `net.request` URL
- **D-023** (2026-12-22, Accepted) Release with GoReleaser from GitHub Actions when a `v*` tag is pushed: archives for Linux, macOS and Windows on amd64 and arm64 with `checksums.txt` and build attestations, the rule pack with its checksum, and a Homebrew cask in `kechol/homebrew-tap` pushed with a token that `actions/create-github-app-token` mints for each release from a GitHub App (variable `HOMEBREW_TAP_APP_CLIENT_ID`, secret `HOMEBREW_TAP_APP_PRIVATE_KEY`), limited to `contents: write` on `kechol/homebrew-tap` and available only to the `release` environment; `go install github.com/kechol/buhin/cmd/buhin@<version>` is the other install path
- **D-024** (2026-12-22, Accepted) Document the rule format for rule authors in `docs/rule-reference.md`, generated from `schema/rule.v1.schema.json` (which carries a description for every property and selector), the selector modes in `internal/detect` and `rules/categories.yaml`; a test keeps the reference current and the selector names in the schema, the code and spec §5.2 equal, while spec §6 stays the definition of what the fields mean
- **D-025** (2026-12-23, Accepted) Add the AI providers `claude-code` and `codex`, which run the installed `claude -p` and `codex exec` found on `PATH` as subprocesses (no new dependency and no new setting) with the request schema as their structured output, no tools, an empty working directory, the user's settings for the CLI ignored and the CLI's own sign-in; `model` is optional for them (the CLI's default model, cached under `default` and the CLI's version); buhin reads the answer and token counts from the CLI's JSON events and rejects any answer whose events show a tool call other than the structured answer
