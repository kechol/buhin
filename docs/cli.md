# Command reference

<!-- Generated from the command definitions by `go test ./cmd/buhin -run TestCLIReference -update`. Do not edit. -->

Every command and flag of `buhin`. How to use them together is in [the user manual](usage.md); exact behavior is in [the specification](spec.md).

## buhin

buhin identifies the technologies a website uses from external access alone.

`buhin <target>` is shorthand for `buhin scan <target>`.

## buhin diff

Output the difference between two results

```text
buhin diff <old.json> <new.json> [flags]
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--json` |  | output the difference as JSON |

## buhin doctor

Diagnose the browser, the rule pack and the LLM configuration

```text
buhin doctor
```

## buhin mcp

Start as an MCP server (stdio)

```text
buhin mcp
```

## buhin rules

Update, check and show rules; AI-assisted proposal and review

```text
buhin rules <subcommand>
```

## buhin rules check

Format rules, check schemas and regular expressions, and run tests

```text
buhin rules check [path...] [flags]
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--no-fix` |  | do not rewrite files; fail when one is not in canonical form |

## buhin rules propose

Have AI propose rules from a bundle's unexplained evidence

```text
buhin rules propose <bundle> [flags]
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--negative stringArray` |  | a directory of unrelated bundles a proposal must not match (repeatable); ./testdata is used when present |

## buhin rules review

Approve, edit or reject validated proposals one by one

```text
buhin rules review
```

## buhin rules show

Show a technology's rule definition (after patches) and its origin

```text
buhin rules show <id>
```

## buhin rules update

Fetch the latest distributed pack and verify its checksum

```text
buhin rules update
```

## buhin scan

Scan and judge targets (a URL, a host name or a bundle directory)

```text
buhin scan <target>... [flags]
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--active` |  | probe paths specified by rules, fetch an error page and take JARM |
| `--ai` |  | pass unexplained evidence to an LLM for identification |
| `--allow-private` |  | allow private, loopback and link-local destinations |
| `-c`, `--concurrency int` | `4` | number of targets scanned in parallel |
| `--dry-run` |  | with --ai, print what would be sent to the LLM instead of sending it |
| `-H`, `--header header` |  | add a request header (repeatable) |
| `-i`, `--input file` |  | read URLs from file, one per line, # starts a comment; - reads standard input |
| `--insecure` |  | skip TLS certificate verification |
| `--json` |  | write one target as one line of JSON (JSONL) |
| `--no-cache` |  | neither read nor write the AI response cache |
| `--render` |  | run JavaScript in a headless browser |
| `--save dir` |  | save the evidence bundle to dir (&lt;dir&gt;/&lt;host&gt;/ for several targets) |
| `--timeout duration` | `30s` | time limit per target |
| `-v`, `--verbose` |  | add all evidence, low-confidence detections and unexplained evidence to text output |

## buhin version

Show the version of buhin and of the rule pack

```text
buhin version
```

