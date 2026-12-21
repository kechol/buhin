# Security policy

## Reporting a vulnerability

Report vulnerabilities privately through GitHub:
[Report a vulnerability](https://github.com/kechol/buhin/security/advisories/new) on the repository's
Security tab. Do not open a public issue, pull request or discussion for a vulnerability.

Include what an attacker controls (a target site, a URL list, a rule file, an MCP request), the steps or a
minimal bundle that reproduces the problem, and the buhin version (`buhin version`). The report is
acknowledged, and a fix is coordinated with you before the details are made public.

## Supported versions

Fixes are made on `main` and shipped in the next release. Only the latest release is supported.

## Scope

buhin fetches pages an untrusted party controls and can pass their content to an LLM, so the following
are security issues:

- Reaching a private, loopback or link-local address without `--allow-private`, or any such address
  through `buhin mcp`, including through redirects, DNS answers, proxies or the rendering browser.
- Sending `-H` values to an origin other than the target's.
- Secrets that should be redacted (cookie values, `Authorization` headers, `-H` values, credentials in
  URLs, tokens, email addresses) appearing in results, saved bundles, logs or requests to the LLM; an API
  key appearing anywhere.
- Content of a scanned page that makes an AI claim pass validation, or that makes buhin act on
  instructions in it.
- Resource exhaustion from a response, such as a decompression bomb or a regular expression that escapes
  its time limit.
- `buhin rules update` installing a pack whose checksum does not match.
- A page's JavaScript escaping the isolated browser context, or downloads and permission requests that are
  not refused.

Not security issues (open a regular issue instead): wrong or missed detections, a site blocking buhin,
vulnerabilities in the scanned sites themselves, and vulnerabilities in Chrome or Chromium.

The threats buhin defends against and how are listed in [spec §10](docs/spec.md#10-safety).
