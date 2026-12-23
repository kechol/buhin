# Writing rules

buhin detects a technology when a rule's signals match the evidence it collected. This guide shows how to
write your own rules, how to change distributed rules with patches, and how to test both. Every field,
selector and category is listed in [the rule format reference](rule-reference.md); how buhin judges them is
in [spec §6](spec.md#6-rule-format-buhinrulev1).

## Where rules live

| Layer | Location | Who writes it |
| --- | --- | --- |
| Rule pack | Built into buhin, or downloaded by `buhin rules update` | The buhin project: rules converted from [webappanalyzer](https://github.com/enthec/webappanalyzer), buhin's own rules and patches |
| User rules | `~/.config/buhin/rules/*.yaml` | You |
| Proposals | `~/.config/buhin/rules/proposed/` | AI, through `buhin rules propose`; not used until you approve them |

User rules are layered on top of the pack. A file whose `id` is new adds a technology; a complete rule with
the `id` of a distributed one replaces it; a patch (a file with a `patch` key) changes parts of it. Only
the files directly in `~/.config/buhin/rules/` are loaded, not subdirectories.

## The workflow

1. Save a bundle of a site that uses the technology: `buhin www.example.com --save ./example-bundle`.
2. Find evidence that identifies it: `buhin ./example-bundle -v` lists every piece of evidence and the
   unexplained evidence. `--render` when saving adds JavaScript globals and the requests the page makes.
3. Write the rule (or a patch) in `~/.config/buhin/rules/<id>.yaml`.
4. Add a test that points at the bundle.
5. Run `buhin rules check`. It rewrites the file to canonical form, validates it and runs its tests.
6. Judge the bundle again: `buhin ./example-bundle` should now show the technology.

## A first rule

Suppose pages that embed the (fictional) Acme Chat widget load
`https://widget.acme-chat.example/v2/loader.js`. Save this as `~/.config/buhin/rules/acme-chat.yaml`:

```yaml
schema: buhin.rule/v1
id: acme-chat
name: Acme Chat
categories: [live-chat]
detect:
  any:
    - id: loader
      in: html.script.src
      regex: '//widget\.acme-chat\.example/v(\d+)/'
      version: '$1'
tests:
  - bundle: example-bundle
    expect: {detected: true, version: '2'}
provenance:
  origin: user
  license: MIT
```

```console
$ buhin rules check
checked 1 files: 0 errors, 0 warnings, 1 tests (0 failed)
$ buhin ./example-bundle
...
live-chat
  ◐ Acme Chat 2      0.70  script: https://widget.acme-cha…
```

| Field | Content |
| --- | --- |
| `schema` | Always `buhin.rule/v1` |
| `id` | Lowercase letters, digits and `-`. Must equal the file name without `.yaml`, and never changes |
| `name` | The name shown in results |
| `categories` | Category slugs, such as `cms`, `analytics` or `live-chat`. The list is in [the reference](rule-reference.md#categories); `rules check` rejects an unknown one |
| `detect.any` | The signals; the technology is detected when any of them matches |
| `tests` | Bundles and what judging them should give (optional, but recommended) |
| `provenance` | `origin` is `user` for your own rules; `license` is the license you share the rule under |

Optional fields: `detect.none` (signals that cancel the detection), `relations` (other technologies this one
implies, requires or excludes) and `meta` (`website`, `cpe`, `description` and so on, not used for
detection). [The reference](rule-reference.md) lists every field.

## Signals

A signal names a kind of evidence with `in`, and tests its value with exactly one operator.

```yaml
- id: powered-by # unique within the rule
  in: http.header # the selector: which kind of evidence
  name: x-powered-by # extra field for headers, cookies and meta
  prefix: 'AcmeServer/' # the operator
  weight: 0.8 # optional; how much this match counts
```

Commonly used selectors (the full list, with when each is collected, is in
[the reference](rule-reference.md#selectors)):

| Selector | Matched against | Extra field |
| --- | --- | --- |
| `http.header` | A response header value | `name` |
| `http.cookie` | A cookie value (only its shape is kept, so `exists: true` is the usual test) | `name` |
| `html.meta` | A meta tag's content | `name` |
| `html.script.src` | A script URL | |
| `html.dom` | Elements matching a CSS selector: their text, or an attribute | `select`, optionally `attr` |
| `dns.cname`, `dns.txt`, `dns.ns`, `dns.mx` | DNS record values | |
| `asset.favicon.mmh3` | The favicon hash | |
| `js.global` | A JavaScript value, such as `Acme.version` (needs `--render`) | `path` |
| `net.request` | URLs the page requested while rendering (needs `--render`) | |
| `probe.body`, `probe.header` | The response to a path you name (needs `--active`) | `path` |

A signal whose evidence was not collected (for example `js.global` without `--render`) counts as not
evaluated, not as a mismatch.

| Operator | Matches when the value |
| --- | --- |
| `exists: true` | is present at all |
| `equals: '...'` | is exactly the text |
| `one_of: ['...', '...']` | is exactly one of the texts |
| `prefix: '...'` / `suffix: '...'` | starts / ends with the text |
| `contains: '...'` | contains the text |
| `regex: '...'` | matches the regular expression |

Matching ignores case unless the signal sets `case: true`.

Prefer string operators: they are faster and harder to get wrong. `rules check` warns when a `regex`
could be a string operator. Write regular expressions in RE2 syntax (Go's `regexp`); patterns RE2 cannot
compile, such as lookaheads, run on a slower engine with a time limit, and `rules check` lists them.

### Versions

`version` turns a match into a version string: `$1` to `$9` are the regular expression's groups, `$value` is
the whole value, and other text is kept as it is (`'$1.$2'`, `'v$1'`). An empty result means no version.

### Weights and confidence

Each signal has a weight from 0 to 1; when you leave it out, a default for its selector applies (for
example 0.8 for `html.meta` and 0.7 for `html.script.src`; the table is in
[spec §7.2](spec.md#72-confidence)). The confidence of a detection combines the weights of every signal
that matched, so two independent signals give more confidence than either alone. Raise a weight for
evidence only this technology produces; lower it for evidence other products may share.

### Identifiers

A signal can also report an account ID found in the value, such as a tag manager container ID:

```yaml
- id: container
  in: html.script.src
  regex: 'tag\.acme-analytics\.example/js\?id=(AA-[0-9]+)'
  identifier: {type: acme-analytics, value: '$1'}
```

The IDs appear under `identifiers` in the result while the technology is detected.

## Combining signals

```yaml
detect:
  any:
    - id: meta-generator
      in: html.meta
      name: generator
      prefix: 'AcmeCMS'
    - id: theme-and-api # an all group holds when every signal in it matches
      weight: 0.7
      all:
        - in: html.dom
          select: 'link[href*="/acme-themes/"]'
          exists: true
        - in: html.dom
          select: 'link[rel="https://api.acme-cms.example/"]'
          exists: true
  none: # a match here cancels the detection
    - id: not-acme-lite
      in: html.meta
      name: generator
      prefix: 'AcmeCMS Lite'
relations:
  implies:
    - {id: php}
```

- `all` groups can appear inside `any`, one level deep. Signals inside a group may leave out `id`.
- A cancelled detection is listed under `suppressed` in the JSON output, with the signal that cancelled it.
- `implies` reports the implied technology with the confidence of this one (times an optional `weight`).
  `requires` limits a rule to sites where another technology was detected; `excludes` withdraws a
  technology this one rules out.

## Patches

A patch changes a distributed rule without copying it. First look at the rule and its signal IDs:

```sh
buhin rules show jquery
```

Then write `~/.config/buhin/rules/jquery.yaml`:

```yaml
schema: buhin.rule/v1
id: jquery
patch:
  add:
    - id: wp-ver-query
      in: html.script.src
      regex: '/jquery(?:\.min)?\.js\?ver=(\d+(?:\.\d+)+)'
      weight: 0.8
      version: '$1'
```

| Key | Effect |
| --- | --- |
| `disable` | A list of signal IDs to turn off |
| `add` | Signals added to `detect.any` |
| `set` | Replaces `name`, `categories`, `relations` or `meta` |

`rules check` reports a patch that disables a signal that does not exist, adds a signal ID that already
exists, leaves no signal, or names a technology no rule has. When you scan, such a patch is skipped with a
warning and the rule stays as it was. `buhin rules show jquery` lists each patch applied above the rule.

## File format

Rules are a strict subset of YAML:

- Write patterns and versions in single quotes (`'^Acme/(\d+)'`). In single quotes a backslash is an
  ordinary character, so regular expressions need no extra escaping.
- Anchors, aliases, tags, several documents in one file and duplicate keys are errors, and so is a key the
  format does not define.
- `rules check` rewrites each file to canonical form (key order and indentation) and keeps comments.
  `rules check --no-fix` changes nothing and fails when a file is not in canonical form, for use in CI.

## Tests

```yaml
tests:
  - bundle: example-bundle
    expect: {detected: true, version: '2'}
  - bundle: unrelated-bundle
    expect: {detected: false}
```

A test judges the bundle with the rule pack plus the rules being checked, and compares the outcome with
`expect`. A bundle path is looked up next to the rule file first, then from the working directory. A test
with `detected: false` on a bundle of an unrelated site catches a rule that matches too much.

`buhin rules check [path...]` checks files or directories you name; without paths it checks your user rules
the same way scans load them. It exits with 1 when any error or test failure was found.

## Rules proposed by AI

With [AI judgment configured](usage.md#setting-up-ai-judgment), buhin can draft rules for you:

```sh
buhin rules propose ./example-bundle --negative ./other-bundles
buhin rules review
```

`propose` asks the LLM to identify technologies in the bundle's unexplained evidence and write a rule for
each one no rule detected. A draft is kept only when it is valid, uses RE2 regular expressions, matches the
bundle it came from, matches none of the unrelated bundles (`--negative`, and `./testdata` when present),
and its patterns are specific enough. Kept drafts wait in `~/.config/buhin/rules/proposed/`.

`review` shows each draft with the evidence it was written from, and lets you approve it (it moves into
your user rules), edit it, reject it or skip it. Nothing is used for detection until you approve it.

## Contributing a rule to buhin

Rules that identify a technology for everyone are welcome in the repository: new rules go in
`rules/own/`, and changes to converted rules go in `rules/patches/` (the files in `rules/imported/` are
generated and never edited). Rules in the repository use `origin: own` and `license: GPL-3.0-only`, must
compile with RE2, and should have tests with a bundle under `testdata/bundles/`. See
[CONTRIBUTING.md](../CONTRIBUTING.md).
