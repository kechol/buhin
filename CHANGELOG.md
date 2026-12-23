# Changelog

Notable changes to buhin, newest first. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and versions follow [Semantic Versioning](https://semver.org/). Rule pack updates are versioned separately
(`buhin version` shows both) and are not listed here.

## [Unreleased]

## [0.2.0] - 2026-12-24

### Added

- A rule format reference, [docs/rule-reference.md](docs/rule-reference.md), listing every field of a rule
  file, the selectors and the categories; the rule schema now describes each field for editors that show it.
- `--ai` and `buhin rules propose` can run through Claude Code or Codex installed on your machine
  (`ai.provider: claude-code` or `codex`), using the CLI's own sign-in; `buhin doctor` shows the CLI's path and
  version.

## [0.1.0] - 2026-12-22

### Added

- `buhin scan` (and the shorthand `buhin <target>`) identifies the technologies of a site from one ordinary
  visit: the page, the files it references, DNS records and the TLS certificate. Every detection carries its
  evidence, the rule signals that matched and a confidence.
- Depth flags: `--render` runs the page in a headless browser, `--active` probes paths named by rules and
  takes a JARM fingerprint, and `--ai` asks an LLM (Anthropic or an OpenAI-compatible API) about evidence
  no rule explained.
- Text output grouped by category, and `--json` output in the `buhin/v1` format defined by
  `schema/result.v1.schema.json`.
- `--save` stores the evidence as a bundle, with secrets redacted; scanning the bundle judges it again
  without the network.
- `buhin diff` compares two results.
- A rule pack built from webappanalyzer and buhin's own rules, with `buhin rules update`, `check` and
  `show`, and user rules and patches in `~/.config/buhin/rules/`.
- `buhin rules propose` and `buhin rules review` draft rules with AI, check them, and add them after review.
- `buhin mcp` serves a `scan` tool to MCP clients.
- `buhin doctor` checks the browser, the rule pack, user rules and the AI configuration.
- Release archives for Linux, macOS and Windows with checksums and build attestations, and a Homebrew
  cask: `brew install --cask kechol/tap/buhin`.

[Unreleased]: https://github.com/kechol/buhin/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/kechol/buhin/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/kechol/buhin/releases/tag/v0.1.0
