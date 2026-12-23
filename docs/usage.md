# buhin user manual

This manual shows how to use buhin day to day. Every command and flag is listed in
[the command reference](cli.md); exact behavior and limits are in [the specification](spec.md).
[日本語版](usage.ja.md)

## Contents

- [Scanning a site](#scanning-a-site)
- [Reading the text output](#reading-the-text-output)
- [JSON output](#json-output)
- [Status and exit codes](#status-and-exit-codes)
- [Looking deeper: --render, --active and --ai](#looking-deeper---render---active-and---ai)
- [Sending headers](#sending-headers)
- [Saving evidence and judging again](#saving-evidence-and-judging-again)
- [Comparing two results](#comparing-two-results)
- [Rules](#rules)
- [Setting up AI judgment](#setting-up-ai-judgment)
- [Using buhin from an MCP client](#using-buhin-from-an-mcp-client)
- [Checking your setup](#checking-your-setup)
- [Files buhin uses](#files-buhin-uses)
- [Network behavior](#network-behavior)
- [Troubleshooting](#troubleshooting)

## Scanning a site

```sh
buhin www.example.com                  # https:// is added when no scheme is given
buhin https://www.example.com/pricing  # any URL; buhin follows redirects
buhin www.example.com www.example.org  # several targets
buhin -i sites.txt                     # one target per line; # starts a comment
cat sites.txt | buhin -i -             # - reads the list from standard input
```

`buhin <target>` is shorthand for `buhin scan <target>`. A target is a URL, a host name or a saved bundle
directory (see [Saving evidence](#saving-evidence-and-judging-again)).

By default buhin behaves like one ordinary visit. It fetches:

- the page, following redirects;
- the scripts, stylesheets, source maps and icons the page references, and `/robots.txt`;
- the DNS records of the host and its registrable domain;
- the TLS certificate of the connection.

It does not run JavaScript, request paths the page does not reference, or send anything to an LLM unless
you ask for it with a [depth flag](#looking-deeper---render---active-and---ai).

Several targets are scanned in parallel (`-c`, 4 by default), each within its own time limit (`--timeout`,
30 seconds by default). Results are written in the order the targets were given. Progress and warnings go to
standard error, so standard output carries only results.

## Reading the text output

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

- The first line is the final URL, the HTTP status code (or `blocked` / `error`), the depth flags used and
  the time taken.
- Detections are grouped by their first category. Each line shows the technology, its version when one was
  found, its confidence (0 to 1) and the strongest evidence behind it.
- `implied by wordpress` means PHP was not seen directly: the rule for WordPress implies it.
- `[AI]` marks a detection that came from AI judgment.
- `identifiers` lists account IDs found on the page, such as a Google Tag Manager container ID.

The mark before each detection is its band:

| Mark | Band | Confidence | Shown |
| --- | --- | --- | --- |
| ● | confirmed | 0.9 or more | always |
| ◐ | likely | 0.6 to below 0.9 | always |
| ○ | possible | 0.3 to below 0.6 | with `-v` |

Detections below 0.3 never appear in the text output; the JSON output has all of them.

`-v` adds, under each detection, every piece of evidence with the rule signal it matched
(`wordpress#meta-0` is the signal `meta-0` of the rule `wordpress`). It also lists the unexplained evidence:
facts buhin observed that no rule accounts for.

Colors are used only on a terminal; set `NO_COLOR` to turn them off.

## JSON output

`--json` writes one line of JSON per target (JSON Lines). It always holds every detection, all of its
evidence, the unexplained evidence and the warnings; there are no options that filter it.

```sh
buhin -i sites.txt --json > results.jsonl
buhin www.example.com --json | jq -r '.technologies[] | [.name, .version // "", .confidence] | @tsv'
```

The main fields:

| Field | Content |
| --- | --- |
| `status` | `ok`, `blocked` or `error`; with `error`, the `error` field gives the reason |
| `target` | The URL that was scanned |
| `flags` | The depth flags used |
| `rules` | The rule pack version, with `+user` when your own rules were loaded |
| `technologies` | Detections, highest confidence first, each with `id`, `name`, `categories`, `version`, `cpe`, `confidence`, `source` (`rule`, `implied` or `ai`), `scope` (`first-party` or `third-party`) and `evidence` |
| `identifiers` | Account IDs with their type, such as `gtm` or `ga4` |
| `suppressed` | Detections withdrawn by a rule, with the reason |
| `unexplained` | Evidence no rule explained |
| `warnings` | Problems that did not stop the scan, such as an asset that could not be fetched |
| `ai` | Model and token counts, only when AI judged the target |

The full format is defined by [`schema/result.v1.schema.json`](../schema/result.v1.schema.json) and
described in [spec §9.1](spec.md#91-json-buhinv1). Without `--ai`, the same input and the same rules always
give the same output apart from `scanned_at`.

## Status and exit codes

| Status | Meaning |
| --- | --- |
| `ok` | The page was fetched and judged |
| `blocked` | The site answered with a bot challenge (a CAPTCHA or JavaScript challenge page), or reset the connection instead of answering. buhin reports the protection product when it can identify it and does not try to get around it |
| `error` | The page could not be fetched. DNS evidence is still judged |

| Exit code | Meaning |
| --- | --- |
| 0 | Every target is `ok` |
| 1 | At least one target is `blocked` or `error` |
| 2 | Usage error, such as an unknown flag |

A failure of AI judgment is a warning and does not change the exit code.

## Looking deeper: --render, --active and --ai

The three depth flags go beyond an ordinary visit. They are independent and can be combined.

| Flag | What it adds | Cost |
| --- | --- | --- |
| `--render` | Runs the page in a headless Chrome or Chromium: JavaScript globals such as version variables, the requests the page makes, the rendered DOM and cookies set by scripts | Slower; needs a browser |
| `--active` | Requests paths that rules name, one nonexistent path (to see the error page) and takes a JARM fingerprint of the TLS server | Sends requests a visitor would not send |
| `--ai` | Sends the evidence no rule explained to an LLM and asks it to identify technologies | Sends data to your LLM provider; costs tokens |

### --render

buhin uses an installed Chrome or Chromium. When there is none, the first `--render` downloads Chromium
into the cache and says so. Each target gets its own isolated browser context; downloads and permission
requests are refused, and buhin never clicks or scrolls. All browser traffic goes through buhin, so the
same destination checks apply as for ordinary requests.

### --active

Use `--active` only on sites you manage or have permission to scan. The first time you use it on a
terminal, buhin asks you to confirm this and remembers your answer. Active mode respects `Disallow` in
`robots.txt`, and requests a rule's paths only when other evidence already points to that technology. It
never tries to bypass authentication, test for vulnerabilities or guess paths. With `-v`, every request it sent
or skipped is listed on standard error.

### --ai

`--ai` needs a provider configured ([Setting up AI judgment](#setting-up-ai-judgment)). It does not change
what the rules detected; it only adds detections for evidence the rules could not explain.

- What is sent: the unexplained evidence (script URLs, request hosts, unknown headers and cookie names,
  meta tags, HTML comments) and short fragments taken from scripts, such as license comments. Values are
  redacted and shortened first; whole files are never sent.
- `--ai --dry-run` prints what would be sent and the estimated token count, and sends nothing.
- Every claim is checked mechanically: it must cite evidence that was sent and use a known category. A
  library named only from script fragments must exist in the npm registry; buhin sends the package name
  alone to `registry.npmjs.org` to check.
- A detection by AI alone has a confidence of at most 0.6 and a version of at most its major number.
- Answers are cached for 30 days; `--no-cache` neither reads nor writes the cache.

## Sending headers

```sh
buhin www.example.com -H 'Cookie: session=...'        # see the site as a signed-in user
buhin www.example.com -H 'Accept-Language: ja'
buhin www.example.com -H 'User-Agent: my-audit/1.0'
```

`-H` can be repeated. Headers go only to the target's own origin, never to third-party assets or to a
redirect that leaves the origin. A `User-Agent` set with `-H` applies to every request.

Values passed with `-H`, cookie values and `Authorization` headers are redacted from the evidence when
they are 8 characters or longer, so they appear neither in results nor in saved bundles.

## Saving evidence and judging again

```sh
buhin www.example.com --save ./bundle        # collect and save the evidence
buhin ./bundle                               # judge the saved evidence again, without the network
buhin -i sites.txt --save ./bundles          # several targets: ./bundles/<host name>/
```

A bundle is a directory holding everything buhin observed for one target:

| File | Content |
| --- | --- |
| `manifest.json` | The input, the final URL, the time, the flags used, the buhin version and the status |
| `evidence.jsonl` | One evidence record per line |
| `bodies/` | The fetched HTML, scripts and stylesheets |

Judging a bundle gives the same result as the original scan apart from `input` and `scanned_at`. Use
bundles to try new rules, to compare rule pack versions, or to report a missed detection. `--render` and
`--active` are ignored for a bundle (with a warning); `--ai` still works.

Cookie values, `Authorization` headers, credentials in URLs, token-like strings and email addresses are
redacted before anything is saved. A bundle still contains the pages and scripts the site served, so treat
it like the site's content before sharing it.

## Comparing two results

```sh
buhin www.example.com --json > before.json
# ... later ...
buhin www.example.com --json > after.json
buhin diff before.json after.json
```

```text
+ Acme Chat 2
- jQuery 3.7.1
~ WordPress 6.4.2 -> 6.5.0
```

`+` is a technology added, `-` one removed and `~` a version change; a change in confidence alone is not a
difference. `--json` writes the difference as JSON. The exit code is 0 for no difference, 1 for a
difference and 2 for an error. Each input must be a single `--json` result.

## Rules

buhin detects technologies with rules, compiled into a rule pack that is built into the binary.

```sh
buhin version                  # buhin's version and the rule pack's version and date
buhin rules update             # download the latest pack and verify its checksum
buhin rules show wordpress     # a rule as buhin uses it, and where it came from
```

`rules update` installs a newer pack only when its checksum matches; scans never update on their own.
buhin warns when the pack in use is 30 days old or more.

You can add your own rules and change the distributed ones with patches in `~/.config/buhin/rules/`.
[The rule writing guide](rules.md) explains how.

## Setting up AI judgment

AI judgment is configured in `~/.config/buhin/config.yaml` or with environment variables. The API key is
never written in the file: the file names the environment variable that holds it.

Anthropic:

```yaml
ai:
  provider: anthropic
  model: claude-haiku-5-5          # any model your account offers
  api_key_env: ANTHROPIC_API_KEY
```

An OpenAI-compatible API, a gateway or a local inference server:

```yaml
ai:
  provider: openai-compatible
  model: your-model-name
  base_url: http://localhost:11434/v1
  api_key_env: OPENAI_API_KEY      # omit when the server needs no key
```

Claude Code or Codex, installed and signed in on this machine (`claude` or `codex` on your `PATH`):

```yaml
ai:
  provider: claude-code            # or codex
  model: claude-haiku-5-5          # optional; omit to use the CLI's default model
```

buhin runs `claude -p` or `codex exec` with no tools, in an empty temporary directory and without your
settings for the CLI (such as hooks and MCP servers), and stops it, with any process it started, as soon as
its output shows a tool in use; on Windows only the CLI's own process is stopped. The query uses the CLI's own
sign-in and is billed to that account. The CLI adds its own instructions to every query: they count in the
tokens `ai` reports but not against `max_input_tokens`, and Codex's are much longer (about 12,000 tokens,
against about 1,000 for Claude Code). Without `model`, the result's `ai.model` is the model Claude Code
reports, or `default` for Codex.

| Key | Environment variable | Content |
| --- | --- | --- |
| `provider` | `BUHIN_AI_PROVIDER` | `anthropic`, `openai-compatible`, `claude-code` or `codex` (required) |
| `model` | `BUHIN_AI_MODEL` | Model name (required, except for `claude-code` and `codex`) |
| `api_key_env` | `BUHIN_AI_API_KEY_ENV` | The variable that holds the API key (required for `anthropic`; not used by `claude-code` and `codex`) |
| `base_url` | `BUHIN_AI_BASE_URL` | API endpoint (required for `openai-compatible`; not used by `claude-code` and `codex`) |
| `max_input_tokens` | `BUHIN_AI_MAX_INPUT_TOKENS` | Upper limit of evidence sent per target |

Environment variables take precedence over the file. Run `buhin doctor` to see the settings in effect.
`--ai` without a configuration prints how to set one up and reports the rule-based result only.

## Using buhin from an MCP client

`buhin mcp` runs buhin as an MCP server over standard input and output. It offers one tool, `scan`, with
the arguments `url` (a URL or host name) and `render` (true or false); the tool returns the line
`--json` would write.

A client configuration usually looks like this:

```json
{
  "mcpServers": {
    "buhin": { "command": "buhin", "args": ["mcp"] }
  }
}
```

With Claude Code: `claude mcp add buhin -- buhin mcp`.

Through MCP, private and loopback destinations are always refused, and `--active` and AI judgment are
not available.

## Checking your setup

```sh
buhin doctor
```

```text
browser     /Applications/Google Chrome.app/Contents/MacOS/Google Chrome
rule pack   2026.12.20, built 2026-12-20, 7677 rules (embedded)
user rules  ~/.config/buhin/rules: 1 files, 0 errors, 0 warnings
AI          not configured: set ai.provider (anthropic, openai-compatible, claude-code or codex), ...
```

`doctor` shows the browser `--render` will use, the rule pack, the check results of your own rules and the
AI settings in effect. It never shows the API key itself; for `claude-code` and `codex` it shows where the
CLI is and its version.

## Files buhin uses

buhin follows the XDG base directories (`XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_CACHE_HOME`).

| Path | Content |
| --- | --- |
| `~/.config/buhin/config.yaml` | Configuration (needed only for AI judgment) |
| `~/.config/buhin/rules/` | Your own rules and patches |
| `~/.config/buhin/rules/proposed/` | Rules proposed by AI, waiting for review |
| `~/.config/buhin/active-consent` | Your confirmation for `--active` |
| `~/.local/share/buhin/` | Rule packs downloaded by `rules update` |
| `~/.cache/buhin/ai/` | Cached AI answers |

## Network behavior

- buhin identifies itself with the User-Agent `buhin/<version> (+https://github.com/kechol/buhin)`.
- It limits how many connections and requests it sends to each host, and the size of each response.
- Private, loopback and link-local addresses are refused, including when a public name resolves to one or a
  redirect leads to one. `--allow-private` lifts this, for scanning your own internal sites.
- `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` are respected.
- TLS certificates are verified; `--insecure` skips the verification and records certificate problems in
  `warnings`.
- buhin sends no usage data.

The limits and their values are listed in [spec §4.2](spec.md#42-common-limits).

## Troubleshooting

| Symptom | What to do |
| --- | --- |
| A target is `blocked` | The site serves a bot challenge to buhin, or resets the connection. buhin does not get around it; the protection product is reported when it can be identified |
| `warning: user rule skipped: ...` | One of your rules does not load. Run `buhin rules check` to see the error |
| A warning that the rule pack is old | Run `buhin rules update` |
| `--render` warns that rendering failed | The result is judged from what the ordinary fetch gathered. `buhin doctor` shows which browser is used |
| `--ai` reports that AI is not configured | Set up a provider as in [Setting up AI judgment](#setting-up-ai-judgment) and check with `buhin doctor` |
| A technology is missing or wrong | Save a bundle with `--save`, then write or patch a rule and test it against the bundle ([rules.md](rules.md)) |
