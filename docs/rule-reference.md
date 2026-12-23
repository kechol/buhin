# Rule format reference

<!-- Generated from schema/rule.v1.schema.json, the selector modes and rules/categories.yaml by `go test ./cmd/buhin -run TestRuleReference -update`. Do not edit. -->

Every field of a rule file (`buhin.rule/v1`). How to write and test rules is in [the guide](rules.md); how buhin judges them is in [the specification](spec.md#6-rule-format-buhinrulev1).

## Rule file

A rule file is one YAML file per technology. A patch file has only `schema`, `id` and `patch`; the fields marked required are required in every other file. A slug is lowercase letters, digits and `-`.

| Field | Required | Type | Meaning |
| --- | --- | --- | --- |
| `schema` | yes | `buhin.rule/v1` | The format of the file. |
| `id` | yes | slug | The technology's ID. Must equal the file name without `.yaml`, and never changes. |
| `name` | yes | text | The name shown in results. |
| `categories` | yes | list of slug | Category slugs from `rules/categories.yaml`. |
| `detect` | yes | [detect](#detect) | The signals that detect the technology. |
| `relations` |  | [relations](#relations) | How the technology relates to others. |
| `meta` |  | [meta](#meta) | Facts about the technology. Not used for detection. |
| `tests` |  | list of [test](#test) | Bundles and what judging them should give; `buhin rules check` runs them. |
| `provenance` | yes | [provenance](#provenance) | Where the rule comes from and its license. |
| `patch` |  | [patch](#patch) | Changes to the rule with the same `id`. A patch file has only `schema`, `id` and `patch`. |

## detect

| Field | Required | Type | Meaning |
| --- | --- | --- | --- |
| `any` | yes | list of [signal](#signal) or [`all` group](#all-group) | Signals and `all` groups; the technology is detected when any of them matches. |
| `none` |  | list of [signal](#signal) | Signals that cancel the detection when one of them matches. |

## Signal

| Field | Required | Type | Meaning |
| --- | --- | --- | --- |
| `id` |  | signal ID | The signal's ID, unique within the rule. Patches and results refer to it; may be omitted inside an `all` group. |
| `in` | yes | [selector](#selectors) | The selector: which kind of evidence the signal tests. |
| `name` |  | text | The header, cookie or meta tag to test, for the selectors that take one. |
| `path` |  | text | The JavaScript property for `js.global`, or the path on the target's origin for `asset.file` and `probe.*`. |
| `select` |  | text | The CSS selector for `html.dom`. |
| `attr` |  | text | For `html.dom`, the attribute whose value is tested instead of the element's text. |
| `exists` |  | `true` | Matches when the evidence is present at all. |
| `equals` |  | text | Matches when the value is exactly this text. |
| `one_of` |  | list of text | Matches when the value is exactly one of these texts. |
| `prefix` |  | text | Matches when the value starts with this text. |
| `suffix` |  | text | Matches when the value ends with this text. |
| `contains` |  | text | Matches when the value contains this text. |
| `regex` |  | text | Matches when the value matches this regular expression (RE2 syntax). |
| `case` |  | `true` or `false` | `true` makes matching case-sensitive. |
| `weight` |  | number from 0 to 1 | How much a match counts toward confidence. Defaults to the selector's default weight. |
| `version` |  | text | A template for the version: `$1` to `$9` are the regular expression's captures, `$value` the matched value. |
| `version_map` |  | map of text to text | Versions by matched value, for `one_of` lists such as file hashes. |
| `identifier` |  | object | An account ID the matched value carries, reported in the result's `identifiers`. |
| `identifier.type` | yes | slug | The kind of ID, such as `gtm` or `ga4`. |
| `identifier.value` | yes | text | A template for the ID, expanded like `version`. |

A signal has exactly one operator: `exists`, `equals`, `one_of`, `prefix`, `suffix`, `contains`, `regex`. Matching ignores case unless `case` is `true`.

## `all` group

An item of `detect.any` or `patch.add` that has `all` is a group; any other item is a signal.

| Field | Required | Type | Meaning |
| --- | --- | --- | --- |
| `id` |  | signal ID | The group's ID, unique within the rule. |
| `weight` |  | number from 0 to 1 | How much the group counts when it holds. Defaults to the largest default weight of its signals. |
| `all` | yes | list of [signal](#signal) | Signals that must all match for the group to hold. |

## relations

| Field | Required | Type | Meaning |
| --- | --- | --- | --- |
| `implies` |  | list of object | Technologies detected whenever this one is. |
| `implies[].id` | yes | slug | The implied technology. |
| `implies[].weight` |  | number from 0 to 1 | Multiplies this technology's confidence to give the implied one's. Defaults to 1. |
| `requires` |  | list of slug | The rule is matched only after all of these technologies are detected. |
| `requires_category` |  | list of slug | The rule is matched only after a technology in one of these categories is detected. |
| `excludes` |  | list of slug | Technologies withdrawn when this one is detected with at least their confidence. |

## meta

| Field | Required | Type | Meaning |
| --- | --- | --- | --- |
| `website` |  | text | The technology's website. |
| `cpe` |  | text | A CPE 2.3 name; results fill in the detected version. |
| `oss` |  | `true` or `false` | Whether the technology is open source. |
| `saas` |  | `true` or `false` | Whether the technology is offered as a hosted service. |
| `pricing` |  | list of text | Pricing tags, such as `freemium` or `recurring`. |
| `description` |  | text | A short description of the technology. |

## Test

An item of `tests`.

| Field | Required | Type | Meaning |
| --- | --- | --- | --- |
| `bundle` | yes | text | The bundle directory, looked up next to the rule file first, then from the working directory. |
| `expect` | yes | object | What judging the bundle should give. |
| `expect.detected` | yes | `true` or `false` | Whether judging the bundle detects the technology. |
| `expect.version` |  | text | The version judging should report. |

## provenance

| Field | Required | Type | Meaning |
| --- | --- | --- | --- |
| `origin` | yes | `own`, `imported`, `user`, `ai-proposed` | `own` for buhin's rules, `imported` for converted ones, `user` for yours and `ai-proposed` for AI proposals. |
| `license` | yes | text | The license the rule is shared under, such as `GPL-3.0-only`. |
| `verified` |  | text | The day the rule was written or last checked, as `YYYY-MM-DD`. |
| `source` |  | object | Where an imported rule was converted from. |
| `source.repository` | yes | text | The repository of the imported definition. |
| `source.commit` | yes | text | The commit of the imported definition. |

## patch

See [spec §6.5](spec.md#65-patches) for the order in which patches apply.

| Field | Required | Type | Meaning |
| --- | --- | --- | --- |
| `disable` |  | list of signal ID | IDs of signals to turn off. |
| `add` |  | list of [signal](#signal) or [`all` group](#all-group) | Signals and `all` groups to add to `detect.any`. |
| `set` |  | object | Fields that replace the rule's own. |
| `set.name` |  | text | Replaces `name`. |
| `set.categories` |  | list of slug | Replaces `categories`. |
| `set.relations` |  | [relations](#relations) | Replaces `relations`. |
| `set.meta` |  | [meta](#meta) | Replaces `meta`. |

## Selectors

The values of a signal's `in`. A signal whose evidence was not collected counts as not evaluated, not as a mismatch. Default weights are in [spec §7.2](spec.md#72-confidence).

| Selector | Matched against | Collected |
| --- | --- | --- |
| `http.header` | A response header's value; `name` names the header. | always |
| `http.cookie` | A cookie's value, kept only as its shape; `name` names the cookie. | always |
| `page.url` | The final URL after redirects. | always |
| `html.meta` | A meta tag's content; `name` names the tag. | always |
| `html.script.src` | The URL of a script element. | always |
| `html.script.inline` | The body of an inline script. | always |
| `html.dom` | Elements matching the CSS selector in `select`: their text, or the attribute named by `attr`. | always |
| `html.text` | The page's text. | always |
| `html.raw` | The whole HTML source. Prefer a narrower selector. | always |
| `dns.a` | The target host's A records. | always |
| `dns.aaaa` | The target host's AAAA records. | always |
| `dns.cname` | The target host's CNAME records, including the chain in A and AAAA answers. | always |
| `dns.txt` | TXT records of the target host and its registrable domain. | always |
| `dns.mx` | MX records of the target host and its registrable domain. | always |
| `dns.ns` | NS records of the target host and its registrable domain. | always |
| `dns.caa` | CAA records of the target host and its registrable domain, as `<flag> <tag> "<value>"`. | always |
| `tls.cert.issuer` | The certificate issuer's distinguished name, such as `CN=R11,O=Let's Encrypt,C=US`. | always |
| `tls.cert.san` | Each DNS name or IP address in the certificate's subject alternative names. | always |
| `tls.jarm` | The JARM hash of the server's TLS configuration. | with `--active` |
| `css.var` | The name of a CSS custom property. | always |
| `css.rule` | The body of a stylesheet. | always |
| `asset.bundle` | The body of a JavaScript file the page loads. | always |
| `asset.sourcemap` | The `sources` paths of a source map. | always |
| `asset.favicon.mmh3` | The favicon's hash: the signed 32-bit MurmurHash3 of its base64 encoding. | always |
| `asset.favicon.md5` | The favicon's MD5 hash. | always |
| `asset.file` | The body of a well-known file named by `path`; only `/robots.txt` is fetched by default. | always |
| `js.global` | The value of the JavaScript property named by `path`, such as `next.version`. | with `--render` |
| `net.request` | The URLs the page requested while rendering. | with `--render` |
| `probe.body` | The body of the response to a GET on `path`. | with `--active` |
| `probe.header` | A header, named by `name`, of the response to a GET on `path`. | with `--active` |

## Categories

The slugs `categories` and `requires_category` accept, from `rules/categories.yaml`.

| Slug | Name |
| --- | --- |
| `a-b-testing` | A/B Testing |
| `accessibility` | Accessibility |
| `accounting` | Accounting |
| `advertising` | Advertising |
| `affiliate-programs` | Affiliate programs |
| `analytics` | Analytics |
| `appointment-scheduling` | Appointment scheduling |
| `artificial-intelligence` | Artificial Intelligence |
| `augmented-reality` | Augmented reality |
| `authentication` | Authentication |
| `blogs` | Blogs |
| `browser-fingerprinting` | Browser fingerprinting |
| `buy-now-pay-later` | Buy now pay later |
| `caching` | Caching |
| `cart-abandonment` | Cart abandonment |
| `cdn` | CDN |
| `ci` | CI |
| `cms` | CMS |
| `comment-systems` | Comment systems |
| `containers` | Containers |
| `content-curation` | Content curation |
| `control-systems` | Control systems |
| `cookie-compliance` | Cookie compliance |
| `crm` | CRM |
| `cross-border-ecommerce` | Cross border ecommerce |
| `cryptominers` | Cryptominers |
| `customer-data-platform` | Customer data platform |
| `database-managers` | Database managers |
| `databases` | Databases |
| `development` | Development |
| `digital-asset-management` | Digital asset management |
| `dms` | DMS |
| `documentation` | Documentation |
| `domain-parking` | Domain parking |
| `drupal-themes` | Drupal themes |
| `ecommerce` | Ecommerce |
| `ecommerce-frontends` | Ecommerce frontends |
| `editors` | Editors |
| `email` | Email |
| `feature-management` | Feature management |
| `feed-readers` | Feed readers |
| `font-scripts` | Font scripts |
| `form-builders` | Form builders |
| `fulfilment` | Fulfilment |
| `fundraising-donations` | Fundraising & donations |
| `geolocation` | Geolocation |
| `hosting` | Hosting |
| `hosting-panels` | Hosting panels |
| `iaas` | IaaS |
| `issue-trackers` | Issue trackers |
| `javascript-frameworks` | JavaScript frameworks |
| `javascript-graphics` | JavaScript graphics |
| `javascript-libraries` | JavaScript libraries |
| `live-chat` | Live chat |
| `livestreaming` | Livestreaming |
| `lms` | LMS |
| `load-balancers` | Load balancers |
| `loyalty-rewards` | Loyalty & rewards |
| `maps` | Maps |
| `marketing-automation` | Marketing automation |
| `media-servers` | Media servers |
| `message-boards` | Message boards |
| `miscellaneous` | Miscellaneous |
| `mobile-frameworks` | Mobile frameworks |
| `network-devices` | Network devices |
| `network-storage` | Network storage |
| `operating-systems` | Operating systems |
| `paas` | PaaS |
| `page-builders` | Page builders |
| `payment-processors` | Payment processors |
| `performance` | Performance |
| `personalisation` | Personalisation |
| `photo-galleries` | Photo galleries |
| `programming-languages` | Programming languages |
| `recruitment-staffing` | Recruitment & staffing |
| `referral-marketing` | Referral marketing |
| `remote-access` | Remote access |
| `reservations-delivery` | Reservations & delivery |
| `retargeting` | Retargeting |
| `returns` | Returns |
| `reverse-proxies` | Reverse proxies |
| `reviews` | Reviews |
| `rich-text-editors` | Rich text editors |
| `rum` | RUM |
| `search-engines` | Search engines |
| `security` | Security |
| `segmentation` | Segmentation |
| `seo` | SEO |
| `shipping-carriers` | Shipping carriers |
| `shopify-apps` | Shopify apps |
| `shopify-themes` | Shopify themes |
| `ssl-tls-certificate-authorities` | SSL/TLS certificate authorities |
| `static-site-generator` | Static site generator |
| `surveys` | Surveys |
| `tag-managers` | Tag managers |
| `ticket-booking` | Ticket booking |
| `translation` | Translation |
| `ui-frameworks` | UI frameworks |
| `user-onboarding` | User onboarding |
| `video-players` | Video players |
| `web-frameworks` | Web frameworks |
| `web-server-extensions` | Web server extensions |
| `web-servers` | Web servers |
| `webcams` | Webcams |
| `webmail` | Webmail |
| `widgets` | Widgets |
| `wikis` | Wikis |
| `wordpress-plugins` | WordPress plugins |
| `wordpress-themes` | WordPress themes |
