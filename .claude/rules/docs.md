---
paths:
  - "README*.md"
  - "CHANGELOG.md"
  - "CONTRIBUTING.md"
  - "SECURITY.md"
  - "docs/**"
---

# Documentation

The documents, their readers and the rule that user-visible changes update them in the same commit are in
the file table of `AGENTS.md`. The ledgers (`docs/decisions.md`, `docs/glossary.md`, `docs/backlog.md`)
follow the rules at their top. This file covers how the other documents are written.

## One place for each kind of fact

| Fact | Lives in | Others |
| --- | --- | --- |
| Behavior, limits, formats, initial values | `docs/spec.md` | Link to the spec section |
| Commands and flags | The command definitions, rendered into `docs/cli.md` | Link to `docs/cli.md`; never edit it by hand |
| How to use buhin | `docs/usage.md` | The README gives a quick start and links here |
| Rule fields and selectors, for rule authors | The descriptions in `schema/rule.v1.schema.json`, rendered into `docs/rule-reference.md` | Link to `docs/rule-reference.md`; never edit it by hand |
| How to write rules | `docs/rules.md` | Field lists link to `docs/rule-reference.md`, what the fields mean to spec §6 |
| How to contribute | `CONTRIBUTING.md` (people), `AGENTS.md` (agents) | |

User documents mention a value only when a reader needs it to read the output (such as the band thresholds)
and link to the spec for the rest. When a spec value they mention changes, change them in the same commit.

## Translations

`README.ja.md` and `docs/usage.ja.md` translate `README.md` and `docs/usage.md`. Keep the same sections in
the same order and change both in one commit. Commands and output samples stay identical; only comments
inside code blocks are translated.
Japanese text uses です・ます and these words:

| English | Japanese |
| --- | --- |
| detection | 検出 |
| evidence / unexplained evidence | 証拠 / 説明のつかない証拠 |
| confidence / band | 確信度 / 段階 |
| bundle / rule pack / target | バンドル / ルールパック / ターゲット |
| depth flag | 深さのフラグ |
| redact | 秘匿化する |

The other documents are English only.

## Writing

- Describe the current behavior in the present tense; no history, plans or "new" features. History goes in
  `CHANGELOG.md` and commit messages.
- Use the glossary's terms and never a word from its Avoid column (for example "finding" for detection).
- Examples must work as written: run the commands, pass YAML examples through `buhin rules check`, and take
  output samples from a real run, with hosts replaced by `www.example.com` and products by invented names
  such as "Acme Chat".
- Use relative links. Other documents link to these spec headings, so renaming one breaks them: 4.2, 5.2,
  6, 7.2, 9.1 and 10. After renaming a heading, search for `spec.md#`.

## CHANGELOG.md

Each user-visible change adds one line under `## [Unreleased]`, in `### Added`, `### Changed`, `### Fixed`
or `### Removed`, written for users (what they can now do or what behaves differently), not as a commit
subject. Internal refactors and test-only changes are not listed, nor are rule pack updates. At a release,
`Unreleased` becomes `## [x.y.z] - YYYY-MM-DD`.
