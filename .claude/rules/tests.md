---
paths:
  - "**/*_test.go"
  - "testdata/**"
---

# Tests

Tests are deterministic and never reach a real site or a real LLM (spec §11.4). A task is done only when
`go test ./...` and `go vet ./...` pass; CI runs `go test -race ./...`.

## What to use

| Need | Use |
| --- | --- |
| A web server | `httptest.NewServer` with fictional content. Pass `--allow-private` (or a `Deny` that allows the test port) since it listens on loopback |
| The browser | Skip when none is installed: `needBrowser(t)` in `internal/collect`, `collect.BrowserPath()` and `t.Skip` elsewhere |
| A CLI run | `runCLI(t, stdin, args...)` in `cmd/buhin`, which returns the exit code, stdout and stderr |
| User directories | `t.Setenv("XDG_CONFIG_HOME", t.TempDir())`, and likewise `XDG_DATA_HOME` / `XDG_CACHE_HOME`, so the developer's own rules, packs and caches never leak in |
| LLM answers | Recorded responses: `internal/ai/testdata/*.json` for providers, `testdata/ai/` for end-to-end runs |
| Saved evidence | Bundles in `testdata/bundles/` (synthetic, for rule tests) or `testdata/golden/` |
| Parsers of untrusted input | A fuzz test (`FuzzParseHTML` is the model); spec §11.4 names the HTML parser, the rule loader and the converter |

Table-driven tests are the norm for operators, confidence, relations and the converter.

## Waiting and timing

Never wait with a fixed `time.Sleep`. Wait for an observable event (a request reaching a test server, a
channel closed by a handler) under a `context.WithTimeout` deadline, and fail with a message that says what
never happened.

## A test must be able to fail

Check that a new test fails without the change: revert the fix or invert the condition once and run it.
A test that passes either way, such as asserting that nothing reached a server without first proving the
code under test ran, protects nothing.

## Regenerated files

| Changed | Regenerate | Then |
| --- | --- | --- |
| Scan output (`testdata/golden/*/expected.json`) | `go test ./cmd/buhin -run Golden -update` | Read the diff: every changed line must follow from the change |
| A site in `testdata/sites/` | `go test ./cmd/buhin -run Golden -regenerate [-site <name>]` | Sites with `--render` in `site.json` need a browser |
| A command or flag (`docs/cli.md`) | `go test ./cmd/buhin -run TestCLIReference -update` | |
| The rule schema, a selector's mode or `rules/categories.yaml` (`docs/rule-reference.md`) | `go test ./cmd/buhin -run TestRuleReference -update` | |
| The rule pack (`rules/pack.json.gz`) | see `.claude/rules/rule-files.md` | Golden results usually change too |

Commit regenerated files with the change that caused them.

## Live tests

Tests that call a real model or site run only when asked, through environment variables
(`BUHIN_EVAL_LIVE`, `BUHIN_EVAL_CLAUDE`, `BUHIN_EVAL_INJECTION`) and are skipped otherwise. Never make one
run by default or in CI, and ask before running one, since it spends money or contacts an outside service.

## Fixtures are public

Use reserved names (`example.com`, `*.example`, `192.0.2.0/24`) and invented products such as "Acme Chat".
Never copy a real site's pages, real credentials or tokens into `testdata/`; token-like strings in fixtures
must be obviously fake.
