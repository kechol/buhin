---
paths:
  - "cmd/buhin/**"
---

# Commands and flags

`cmd/buhin` turns arguments into calls to the `internal` packages and decides exit codes. Commands are
defined in spec §2; read it before adding or changing one.

## Design limits from the spec

- **An ordinary visit by default** (spec §1.1). Anything that runs page JavaScript, requests unreferenced
  paths or sends data outside (an LLM, a registry) stays behind an explicit flag, off by default.
- **JSON is canonical.** `--json` always carries everything; do not add flags that filter, select fields
  or change the JSON format. Text output may hide detail behind `-v`.
- **Reproducible from bundles.** A new collection step records what judging needs in the bundle, so that
  judging the bundle again gives the same result (spec §3).
- MCP exposes only what spec §2.4 lists. A new flag is not available through MCP unless the spec says so.

## How a command is built

- One constructor per command, `newXxxCmd(s *streams) *cobra.Command`, registered in `newRootCmd` (or in
  `newRulesCmd` for `rules` subcommands). Maintainer-only commands set `Hidden: true` and stay out of the
  regular help and `docs/cli.md`.
- Read input from `s.in`, write results to `s.out` and notices, progress and warnings to `s.err`. Standard
  output carries only results, so it can be piped.
- Argument checks use `exactArgs(n)`, `noArgs` or `usageError(...)` so a usage problem exits with 2; flag
  parse errors are already turned into usage errors by the root command.
- Exit codes are those of spec §2 for the command (`exitPartial` = 1 for targets `blocked` or failed, or for
  `diff` with differences; 2 for usage errors). A failure of AI judgment is a warning, not an exit code.
- Prompts happen only when both ends are terminals (`isTerminal`); off a terminal the command warns and
  continues, or lists instead of asking, as spec §2 describes for `--active` and `rules review`.
- The `Short` text is the line shown in help and in `docs/cli.md`; keep it a phrase that starts with a
  verb, like the existing ones. Flag descriptions are lowercase phrases without a final period.

## Adding or changing a command or flag

1. Spec §2: the command or option table, defaults, exit codes and notes. A default that may be tuned is an
   initial value in `internal/config/defaults.go`.
2. The constructor and its tests with `runCLI` (`.claude/rules/tests.md`).
3. `go test ./cmd/buhin -run TestCLIReference -update` to regenerate `docs/cli.md`.
4. `docs/usage.md` and `docs/usage.ja.md` where the use is explained, `README.md` / `README.ja.md` if the
   quick start changes, and a line under `Unreleased` in `CHANGELOG.md` (`.claude/rules/docs.md`).
5. `--json` output changes also update `schema/result.v1.schema.json` and the golden results.
