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
| bundle | A directory that stores all evidence of one target so that a scan can be judged again without the network | `manifest.json`, `evidence.jsonl`, `bodies/` | snapshot, archive, dump | - |
| evidence | One fact observed from a target, stored as a record with an ID that is unique within the target | `evidence.jsonl` | observation, artifact, finding | - |
| pack | The distributable file that holds validated and compiled rules, as opposed to the YAML rule files | - | ruleset, signature database | - |
| rule | The detection definition of one technology, written as one YAML file | `buhin.rule/v1` | fingerprint, signature | - |
| selector | The name of a kind of evidence such as `http.header`, shared by the `in` of rules and of evidence, as opposed to a CSS selector | `in` | evidence type, source | - |
| signal | One matching condition inside a rule | `detect.any`, `detect.none` | matcher, pattern, check | - |
| unexplained evidence | Evidence that matched no rule and that AI did not explain either | `unexplained` | unmatched evidence, orphan evidence, unknown evidence | - |
