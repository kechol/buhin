# Contributing to buhin

Thank you for helping. This page covers what you need to send a change: how the project decides behavior,
how to set up and test, and what a pull request should contain. Agents and maintainers follow the more
detailed rules in [AGENTS.md](AGENTS.md); where this page and AGENTS.md differ, AGENTS.md applies.

## Before you start

- [`docs/spec.md`](docs/spec.md) is the single specification of buhin. A change in behavior starts as a
  change to the spec, in the same pull request, with the reason in the commit message. Features the spec
  does not describe are not added; open an issue first to discuss one.
- [`docs/decisions.md`](docs/decisions.md) lists settled decisions (dependencies, architecture, licensing).
  A change that contradicts one needs a new decision first.
- [`docs/glossary.md`](docs/glossary.md) fixes the names of concepts. Use its terms in code, comments and
  messages.
- Missed or wrong detections are best reported with a bundle: `buhin <site> --save ./bundle` stores the
  evidence with cookies, credentials and tokens redacted. Check it before attaching it to a public issue.

## Development setup

- Go, at the version in [`go.mod`](go.mod).
- Chrome or Chromium for the `--render` tests. Without one they are skipped.
- No network is needed for the tests: they use local `httptest` servers and saved bundles.

```sh
go build ./cmd/buhin
./buhin version
```

## Checks

CI runs the following; run them before opening a pull request.

```sh
test -z "$(gofmt -l .)"                                  # formatting
go vet ./...
scripts/check-spdx.sh                                    # every Go file starts with the SPDX identifier
go run ./cmd/buhin rules check --no-fix rules/own rules/patches
go test -race ./...
gh actions-lock --verify                                 # workflows match .github/workflows/actions.lock
```

Some tests compare against files you regenerate when a change is intended:

| What changed | Regenerate with |
| --- | --- |
| The output of a scan (golden results in `testdata/golden/`) | `go test ./cmd/buhin -run Golden -update` |
| The sites the golden bundles come from (`testdata/sites/`) | `go test ./cmd/buhin -run Golden -regenerate` |
| A command or flag ([`docs/cli.md`](docs/cli.md)) | `go test ./cmd/buhin -run TestCLIReference -update` |
| The rule schema or the categories ([`docs/rule-reference.md`](docs/rule-reference.md)) | `go test ./cmd/buhin -run TestRuleReference -update` |
| An action used by a workflow in `.github/workflows/` (its lockfile `actions.lock`) | `gh actions-lock`, from the [gh-actions-lock](https://github.com/github/gh-actions-lock) extension |

Review the regenerated files in the diff; they are part of the change.

## Contributing rules

- New technologies go in `rules/own/<id>.yaml`; changes to converted rules go in `rules/patches/<id>.yaml`.
- `rules/imported/` is generated from [webappanalyzer](https://github.com/enthec/webappanalyzer) by the
  import workflow. Never edit it by hand; fix a converted rule with a patch.
- Rules in `rules/own/` use `provenance: {origin: own, license: GPL-3.0-only}`, compile with RE2, and have
  tests: at least one bundle that detects the technology and one unrelated bundle that does not. Test
  bundles live in `testdata/bundles/`; build them from fictional pages, not from a real site's content.
- [docs/rules.md](docs/rules.md) explains the workflow, and [docs/rule-reference.md](docs/rule-reference.md) lists
  every field.

## Documentation

A change users can see (a command, a flag, the output, a file or a setting) also updates the documents that
describe it, in the same pull request: [README.md](README.md), [README.ja.md](README.ja.md),
[docs/usage.md](docs/usage.md), [docs/usage.ja.md](docs/usage.ja.md) and [docs/rules.md](docs/rules.md).
Add a line under `Unreleased` in [CHANGELOG.md](CHANGELOG.md) as well.
If you cannot update the Japanese translations, say so in the pull request.

## Commits and pull requests

- One commit does one thing. Messages follow the format in [AGENTS.md](AGENTS.md#commit-messages):
  a Conventional Commits subject (`fix(collect): ...`) and a body that gives the reason (`Why:`) and the
  approach (`How:`).
- Write code, comments, documentation and commit messages in English.
- Add or update tests with the change.

## Licensing and public content

- buhin is licensed under GPL-3.0-only. By contributing you agree that your contribution is licensed the
  same way. Every Go source file starts with `// SPDX-License-Identifier: GPL-3.0-only`.
- A new dependency needs a license compatible with GPL-3.0 (MIT, BSD, Apache-2.0 and so on) and a line in
  `docs/decisions.md`.
- Never copy code from GPL projects such as WhatWeb or wappalyzer-next; rule data enters only through the
  converter.
- This repository is public. Use reserved example domains (`example.com`, `.example`) in tests and
  documentation, and never add credentials, private hosts or personal data.

## Releases

A maintainer releases by updating `CHANGELOG.md` (`Unreleased` becomes the version heading) and pushing a signed
tag on `main`: `git tag -s vX.Y.Z -m vX.Y.Z && git push origin vX.Y.Z`.

Pushing the tag runs `.github/workflows/release.yml` (D-023): the tests, then GoReleaser, which builds `linux`,
`darwin` and `windows` binaries for `amd64` and `arm64`, attaches the archives, `checksums.txt` and the rule pack
(`pack.json.gz` and its checksum, which `buhin rules update` downloads) to a GitHub release, and updates the
Homebrew cask in `kechol/homebrew-tap`. The release notes list the commits since the previous tag under Breaking
changes, Features, Bug fixes and Performance; other commit types are left out. Last, `actions/attest` attests every
archive in `checksums.txt`, so a download can be checked with `gh attestation verify <archive> --repo kechol/buhin`.

The job runs in the `release` environment, which admits only `v*` tags. It pushes the cask with a short-lived token
from a GitHub App installed on `kechol/homebrew-tap` with contents write access: the App's Client ID is the
environment variable `HOMEBREW_TAP_APP_CLIENT_ID` and its private key the environment secret
`HOMEBREW_TAP_APP_PRIVATE_KEY`.

## Security issues

Do not report vulnerabilities in public issues. See [SECURITY.md](SECURITY.md).
