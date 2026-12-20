# buhin

buhin identifies the technologies a website uses, from external access alone.

- It examines one site in depth and reports every detection with its evidence.
- Judgment is deterministic rule matching. Generative AI is used only with `--ai`, and only for
  evidence the rules could not explain.
- A single binary written in Go.

> buhin is under development. The specification is `docs/spec.md`.

## Install

Download a binary for your platform from the GitHub releases, or build from source:

```sh
go build ./cmd/buhin
./buhin version
```

## Usage

```sh
buhin www.example.com                 # scan one site; https:// is added when no scheme is given
buhin www.example.com -v              # also show every piece of evidence and low-confidence detections
buhin www.example.com --json          # one line of JSON per target, with all evidence
buhin -i sites.txt -c 8 --json        # read targets from a file (- for standard input)
buhin www.example.com -H 'Cookie: session=...'   # send a header to the target's own origin
```

By default buhin behaves like one ordinary visit: it fetches the page, the scripts, stylesheets and
icons it references, `robots.txt`, DNS records and the TLS certificate. Private and loopback addresses
are refused unless `--allow-private` is given. A site that answers with a bot challenge is reported as
`blocked`; buhin does not try to get around it.

Each detection lists the rule signals that matched and the evidence behind them, with a confidence
between 0 and 1. The exit code is 0 when every target was scanned, 1 when one was `blocked` or failed,
and 2 for a usage error.

### Saving evidence and judging again

```sh
buhin www.example.com --save ./bundle   # store the collected evidence
buhin ./bundle                          # judge the saved evidence again, without the network
```

Cookie values and `Authorization` headers are never saved.

### Rules

buhin ships with a rule pack built from the [webappanalyzer](https://github.com/enthec/webappanalyzer)
technologies (converted, see `NOTICE`) and its own rules.

```sh
buhin rules update            # fetch the latest pack and verify its checksum
buhin rules show wordpress    # a rule after patches, and where it came from
buhin rules check ~/.config/buhin/rules   # format, validate and test your own rules
```

Your own rules and patches go in `~/.config/buhin/rules/`; the rule format is described in
`docs/spec.md` §6.

## License

GPL-3.0-only. See `LICENSE` and `NOTICE`.
