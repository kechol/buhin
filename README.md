# buhin

buhin identifies the technologies a website uses, from external access alone.

[日本語](README.ja.md)

- **Evidence for every detection.** Each technology comes with the rule signals that matched, the evidence
  behind them and a confidence between 0 and 1.
- **An ordinary visit by default.** buhin fetches the page, the files it references, DNS records and the
  TLS certificate. Running JavaScript, probing paths and asking an LLM each need a flag.
- **Deterministic.** Judgment is rule matching: without `--ai`, the same evidence and rules always give the
  same result. Generative AI is used only with `--ai`, and only for evidence the rules could not explain.
- **Reproducible.** Save the evidence of a scan and judge it again later, without the network.
- A single binary written in Go, with a rule pack built in.

> buhin is under development. Behavior is defined by [the specification](docs/spec.md).

## Install

Install with Homebrew on macOS or Linux, or build from source with Go:

```sh
brew install --cask kechol/tap/buhin
# or
go install github.com/kechol/buhin/cmd/buhin@latest
buhin version
```

You can also download an archive for your platform, Windows included, from the
[releases](https://github.com/kechol/buhin/releases) and check it against `checksums.txt`.

`--render` uses an installed Chrome or Chromium, and downloads Chromium on first use when there is none.

## Quick start

```sh
buhin www.example.com
```

```text
https://www.example.com/  (200, 2.0s)

cms
  ◐ WordPress 6.4.2  0.80  meta: generator

programming-languages
  ◐ PHP              0.80  implied by wordpress

javascript-libraries
  ◐ jQuery           0.70  script: https://www.example.com/…

● confirmed  ◐ likely  ○ possible    unexplained evidence: 1 (show with -v)
```

```sh
buhin www.example.com -v                # every piece of evidence and the rules it matched
buhin www.example.com --json            # one line of JSON with everything buhin found
buhin -i sites.txt -c 8 --json          # many sites, from a file (- for standard input)
buhin www.example.com --render          # also run the page's JavaScript
buhin www.example.com --save ./bundle   # keep the evidence ...
buhin ./bundle                          # ... and judge it again, offline
buhin diff before.json after.json       # what changed between two scans
```

A site that answers with a bot challenge is reported as `blocked`; buhin does not try to get around it.
Private and loopback addresses are refused unless `--allow-private` is given. The exit code is 0 when every
target was scanned, 1 when one was `blocked` or failed, and 2 for a usage error.

## Documentation

| Document | For |
| --- | --- |
| [User manual](docs/usage.md) ([日本語](docs/usage.ja.md)) | Reading results, the depth flags, bundles, AI setup, MCP, troubleshooting |
| [Command reference](docs/cli.md) | Every command and flag |
| [Writing rules](docs/rules.md) | Adding your own rules and patching distributed ones |
| [Specification](docs/spec.md) | Exact behavior, limits and formats, and the architecture |
| [Contributing](CONTRIBUTING.md) | Setting up, testing and sending changes |
| [Security policy](SECURITY.md) | Reporting vulnerabilities |
| [Changelog](CHANGELOG.md) | Changes per release |

## Rules

buhin ships with a rule pack built from the [webappanalyzer](https://github.com/enthec/webappanalyzer)
technologies (converted, see `NOTICE`) and its own rules. `buhin rules update` fetches a newer pack and
verifies its checksum. Your own rules and patches go in `~/.config/buhin/rules/`; see
[Writing rules](docs/rules.md).

## License

GPL-3.0-only. See `LICENSE` and `NOTICE`.
