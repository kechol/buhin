# buhin

<!-- doc-setup:begin -->
## Documentation and ledgers

**Markdown ledgers record what exists; git commit messages hold the substance.**
The ledgers (`docs/backlog.md`, `docs/decisions.md`, `docs/glossary.md`) record what exists, one line per
entry. Commit messages hold the reasons, the deliberation and the implementation plans. Ledger entries and
commits are linked by IDs such as `T-012` and `D-003`.

### Files

| File | Contents | In git |
| --- | --- | --- |
| `README.md`, `README.ja.md` | Entry point for users: what buhin does, install, quick start, and links to the other documents. `README.ja.md` is the Japanese translation, kept in step | yes |
| `AGENTS.md` | Instructions for coding agents (`CLAUDE.md` only imports it with `@AGENTS.md`) | yes |
| `CONTRIBUTING.md` | For contributors: how behavior is decided, setup, the CI checks, regenerating test files, contributing rules, commits and licensing. Points to this file for the detailed rules | yes |
| `SECURITY.md` | How to report a vulnerability privately, supported versions, and what counts as a security issue | yes |
| `CHANGELOG.md` | User-visible changes per release. Changes land under `Unreleased`, which becomes the version heading when a release is tagged | yes |
| `docs/spec.md` | Developer-facing: the single specification for buhin v0.1–v0.3 (commands, collection, evidence, rule format, judging, output). Read before implementing; update it before changing behavior | yes |
| `docs/cli.md` | User-facing: every command and flag, generated from the command definitions by `go test ./cmd/buhin -run TestCLIReference -update`. Never edit by hand; the test fails when it is out of date | yes |
| `docs/usage.md` | User-facing manual: scanning, reading results, depth flags, bundles, diff, AI setup, MCP, files, troubleshooting. Explains use and links to the spec for the full limits and values | yes |
| `docs/usage.ja.md` | Japanese translation of `docs/usage.md`, kept in step with it | yes |
| `docs/rules.md` | User-facing guide to writing rules and patches, testing them and reviewing AI proposals. The format itself is defined in spec §6 and `schema/rule.v1.schema.json` | yes |
| `docs/rule-reference.md` | User-facing: every field of a rule file, the selectors and the categories, generated from `schema/rule.v1.schema.json` (its descriptions), the selector modes in `internal/detect` and `rules/categories.yaml` by `go test ./cmd/buhin -run TestRuleReference -update`. Never edit by hand; the test fails when it is out of date | yes |
| `.claude/rules/*.md` | For agents: conventions for specific paths (`go.md`, `tests.md`, `cli.md`, `rule-files.md`, `docs.md`), each listing its paths in front matter. They add to this file and never override it | yes |
| `docs/decisions.md` | Decisions (`D-NNN`) | yes |
| `docs/glossary.md` | Terms and their names in code | yes |
| `docs/backlog.md` | Tasks (`T-NNN`) | no, maintainer-local |

- Keep operational documentation to the files in this table. At the repository root, the only Markdown
  files allowed are `README` (including translations such as `README.<lang>.md`), `AGENTS`, `CLAUDE`,
  `CONTRIBUTING`, `CHANGELOG`, `LICENSE`, `SECURITY` and `CODE_OF_CONDUCT`.
- When another Markdown file seems necessary, check that its role doesn't overlap a ledger or a file in the
  table, and ask before creating it. Once created, add a row to the table. Generic names such as
  `SUMMARY.md`, `NOTES.md`, `PLAN.md` and `TEST_RESULTS.md` are never allowed.
- Put local reports, screenshots and scratch artifacts in `.output/`, which git ignores.
- Don't `@import` a ledger, since it would load in full every session.
  **Read the rules at the top of a ledger before editing it.**
- The backlog is maintainer-local and ignored by git. `Task: T-NNN` trailers refer to it. When it is
  absent, skip the backlog steps below and never invent task IDs.
- Write repository documentation, ledgers, code comments and commit messages in English. Respond to the
  user in their preferred language.

### Workflow

- Before implementing, read `docs/decisions.md` and don't contradict an existing decision. If the work
  requires contradicting one, report it and wait for instructions.
- Before writing code for a choice about architecture, dependencies, the data model, a public API or
  authentication, append one line to `docs/decisions.md` with the status `Proposed`. Change it to
  `Accepted` once approved; until then, write no code that depends on it.
- When starting a task, mark it doing in `docs/backlog.md`, present an implementation plan, and
  **wait for approval before writing code**.
- Check `docs/glossary.md` before naming a new concept (see Terms).
- When asked about past reasons, check `git log --grep` instead of guessing.

### Terms

- `docs/glossary.md` holds every term definition. Code, ledgers, commit messages and conversation use its
  spellings.
- Check it before naming a new concept. Use the existing term when there is one; otherwise add the term
  **before** using it.
- Don't use the words in the Avoid column, and never create two terms for the same thing.
- If an instruction uses a spelling that differs from the glossary or a word from the Avoid column, point
  it out instead of silently replacing it.
- When renaming, keep the old name in the Former name column and replace it in code and ledgers in the
  same commit. A rename that reaches a public API or the data model needs a line in `docs/decisions.md`
  first.
- Follow the format rules at the top of the glossary.

### Commit messages

Use this format for every commit. Don't make summary-only commits such as `update`, `fix` or `wip`.

```text
<type>(<scope>): <one-line summary>

Why: <background in one to three sentences>
How: <the approach taken; the core of the decision, not implementation details>
Alternatives: <options considered and not taken, and why; omit if none>
Impact: <debt taken on or constraints this creates; omit if none>

Task: T-NNN
Decision: D-NNN
Assisted-by: <agent>:<model ID>
```

- Use Conventional Commits types such as `feat`, `fix`, `docs`, `refactor`, `test`, `chore` and `ci`,
  with an optional scope naming the module changed.
- `Task:`, `Decision:` and `Supersedes:` are git trailers with one reference per line; several are
  allowed.
- A change that involves a decision always carries `Decision:`. A change with a related task always
  carries `Task:`. A commit that overturns a decision also carries `Supersedes: D-NNN` for the old one.
- To settle a decision before any code depends on it, the commit that updates `docs/decisions.md`
  carries `Decision:` and gives the reasons in its body.
- An agent-assisted commit ends with exactly one `Assisted-by:` trailer, for example
  `Assisted-by: Claude:claude-opus-5-5`. Add no `Co-Authored-By:` trailer and no generated-by notice.
- A squash merge keeps the body and the trailers in the squashed message.

Look up history with:

```sh
git log --grep='Decision: D-003'          # everything about one decision
git log --grep='Task: T-012' --stat       # what one task changed
git log --oneline -- docs/decisions.md    # decisions in the order they were added
```

### Splitting a ledger

When a ledger meets a split signal in its header, report it instead of starting. After approval:

1. Do it in one go. A staged migration scatters information across two places.
2. Never renumber IDs, since commit trailers would stop resolving.
3. Create `INDEX.md` (one entry per line) in the new directory and move the ledger's rules there.
4. Rewrite this section, including the file table, for the new layout.
5. Keep the migration commit free of anything other than the move.

### OSS and information handling

This repository is published as public OSS. Treat source, examples, commit messages, issues and release
artifacts as public.

- Use fictional or sanitized examples. Never add employer or customer material, internal domains, private
  project names, credentials or tokens.
- Avoid personal email addresses, home-directory paths and machine details in fixtures and documentation.
  Use repository-relative paths, temporary directories and reserved example domains such as
  `example.com`.
- Only contribute code and assets whose redistribution rights are established, and check the license of a
  runtime dependency before adding it.
- Inspect staged changes before describing them as safe to publish. Don't rely on a developer's global
  ignore configuration.
<!-- doc-setup:end -->

## Development

- Before editing a file, read the `.claude/rules/` files whose `paths` match it. Claude Code loads them
  automatically; other agents read them by hand.
- `docs/spec.md` is the single specification. Don't add features it doesn't specify. When the implementation
  needs to differ from it, update the spec first and give the reason in the commit message.
- A change to what users see (commands, flags, output, files, settings) updates, in the same commit, every
  user-facing document in the table above that describes it, translations included. Those documents
  explain use, mention only the values a reader needs to read the output, and link to the spec for the rest.
  Add a line under `Unreleased` in `CHANGELOG.md` for the same change.
- Define every value the spec marks as an "initial value" as a constant in `internal/config/defaults.go`.
- For an item still open in spec §12, proceed with a provisional value and leave `TODO(spec§12)` where it is
  used.
- A task is done only when its acceptance criteria are met and both `go test ./...` and `go vet ./...` pass.
