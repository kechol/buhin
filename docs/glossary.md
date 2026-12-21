# Glossary

> **Rules** (read before editing)
> - Each category is a `## <category>` section that holds one table. One term per row
> - The columns are fixed: `| Term | Definition | Code | Avoid | Former name |`. Don't add or remove columns. Write `-` in an empty cell
>   - Code: the name in code (type, table, file, key and so on)
>   - Avoid: paraphrases that must not be used. Always fill it for terms whose wording tends to drift. Separate several with commas
>   - Former name: the name before a rename, kept so that old commits and code stay searchable
> - **Don't align columns with spaces.** Write cells tightly as `| a | b |` (alignment turns a one-row addition into a whole-table diff)
> - Don't write `|` inside a cell. Rephrase instead
> - A definition is one sentence. State the condition that tells the term apart from others
> - Put each term in one category only. When it spans several, put it in the central one
> - Don't rename categories. Sort rows alphabetically within a category, ignoring case, and insert new rows at their sorted position
> - Before naming a new concept, check here. Use the existing term if there is one; otherwise add it **before** using it
> - Don't create two terms for the same thing. When a similar term exists, revise its definition instead of adding a row
> - Definitions may change and terms may be renamed (unlike decisions.md, this file always shows the current state). However:
>   - Give the reason in the commit message. A rename that reaches a public API or the data model also needs a line in decisions.md and a `Decision:` trailer
>   - After a rename, keep the old name in Former name and replace it in code and ledgers in the same commit
> - Don't write background, history or usage examples. Put them in commit messages
>
> Example:
> ```
> ## Domain
>
> | Term | Definition | Code | Avoid | Former name |
> |---|---|---|---|---|
> | workspace | The organization that is the unit of billing and member management | `Workspace` | team, tenant | project |
>
> ## Development process
>
> | Term | Definition | Code | Avoid | Former name |
> |---|---|---|---|---|
> | Epic | A group of tasks that achieves one goal, one section of backlog.md | - | theme, phase | - |
> ```
>
> **Split signals** (if any applies, split into `docs/glossary/` with one file per category; the procedure is in AGENTS.md):
> more than 300 terms / more than 350 lines excluding the rules / a category with more than 80 terms

---

## Domain

| Term | Definition | Code | Avoid | Former name |
|---|---|---|---|---|
| band | One of the confidence ranges confirmed, likely and possible that decide how a detection is shown in text | - | level, tier, grade | - |
| bundle | A directory that stores all evidence of one target so that a scan can be judged again without the network | `manifest.json`, `evidence.jsonl`, `bodies/` | snapshot, archive, dump | - |
| category | A slug that classifies technologies, defined in `rules/categories.yaml` | `categories` | type, kind, tag | - |
| claim | One technology the LLM names for unexplained evidence, with the evidence IDs it cites, which validation keeps or discards | `ai.Claim` | guess, AI finding, AI hit | - |
| confidence | The number from 0 to 1 that combines the weights of the signals matched for one technology | `confidence` | score, probability, certainty | - |
| depth flag | One of `--render`, `--active` and `--ai`, the flags that go beyond the default fetch | `flags` | scan level, deep mode | - |
| detection | One technology reported for a target with its confidence and evidence | `technologies[]` | finding, result | - |
| evidence | One fact observed from a target, stored as a record with an ID that is unique within the target | `evidence.jsonl` | observation, artifact, finding | - |
| evidence item | One line of the evidence block sent to the LLM, standing for one or more pieces of unexplained evidence or for a fragment | `ai.EvidenceItem` | prompt row, input record | - |
| fragment | A short excerpt from inside a JavaScript bundle or source map, sent to the LLM as its own evidence item | `Selected.Fragments` | snippet, chunk, excerpt | - |
| hit | A signal, or an all group, of one rule that matched evidence, before the hits of a rule are combined into a detection | `detect.Hit` | match result | - |
| identifier | An account or container ID such as a GA4 measurement ID that a rule extracts from evidence and reports beside detections | `identifiers`, `identifier` | tracking ID, account ID, tag ID | - |
| initial value | A number in the spec that may be tuned after evaluation, defined as a constant in `internal/config/defaults.go` | - | default setting, magic number | - |
| matcher | The compiled operator of one signal that tests an evidence value and expands its version and identifier | `detect.Matcher` | compiled pattern | - |
| mode | How a piece of evidence was obtained: passive, assets, render or active | `mode` | phase, level | - |
| negative bundle | A local bundle of an unrelated site that a proposal must not detect | `negativeBundles`, `--negative` | negative example, counterexample | - |
| pack | The distributable file that holds validated and compiled rules, as opposed to the YAML rule files | - | ruleset, signature database | - |
| patch | A file with the same `id` as a distributed rule that disables, adds or overrides parts of it | `patch` | override file, diff | - |
| probe | An active-mode request that buhin sends itself, to a path a rule names or to a nonexistent path for the error page | `probe.body`, `probe.header`, `collect.Probe` | check, scan request, active request | - |
| proposal | A rule written by AI that passed the proposal checks and waits under `rules/proposed/` for review | `proposedDir`, `ai.ProposalRule` | suggestion, candidate rule, draft rule | - |
| provenance | Where a rule came from and under which license | `provenance` | origin info, source info | - |
| rule | The detection definition of one technology, written as one YAML file | `buhin.rule/v1` | fingerprint, signature | - |
| scope | Whether evidence or a detection belongs to the target's registrable domain (first-party) or not (third-party) | `scope` | party, ownership | - |
| selector | The name of a kind of evidence such as `http.header`, shared by the `in` of rules and of evidence, as opposed to a CSS selector | `in` | evidence type, source | - |
| signal | One matching condition inside a rule | `detect.any`, `detect.none` | pattern, check | - |
| target | One URL, host name or bundle given to `scan` | `target`, `input` | site, host, subject | - |
| technology | A product, library or service that rules can detect, identified by a slug | `id` | tech, product, app | - |
| unexplained evidence | Evidence that matched no rule and that AI did not explain either | `unexplained` | unmatched evidence, orphan evidence, unknown evidence | - |
| weight | The contribution from 0 to 1 of one signal or `all` group to confidence | `weight` | score, confidence | - |
