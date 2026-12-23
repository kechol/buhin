# buhin ユーザーマニュアル

buhin を日々使うための手引きです。すべてのコマンドとフラグは[コマンドリファレンス](cli.md)に、正確な挙動と
上限の値は[仕様書](spec.md)にあります。この文書は [docs/usage.md](usage.md) の日本語版で、内容は英語版と同じです。

## 目次

- [サイトを調べる](#サイトを調べる)
- [テキスト出力の読み方](#テキスト出力の読み方)
- [JSON 出力](#json-出力)
- [状態と終了コード](#状態と終了コード)
- [さらに深く調べる: --render・--active・--ai](#さらに深く調べる---render--active--ai)
- [ヘッダーを送る](#ヘッダーを送る)
- [証拠を保存して判定し直す](#証拠を保存して判定し直す)
- [2 つの結果を比べる](#2-つの結果を比べる)
- [ルール](#ルール)
- [AI による判定の設定](#ai-による判定の設定)
- [MCP クライアントから使う](#mcp-クライアントから使う)
- [設定を確かめる](#設定を確かめる)
- [buhin が使うファイル](#buhin-が使うファイル)
- [通信のふるまい](#通信のふるまい)
- [困ったとき](#困ったとき)

## サイトを調べる

```sh
buhin www.example.com                  # スキームがなければ https:// を付ける
buhin https://www.example.com/pricing  # どの URL でもよい。リダイレクトはたどる
buhin www.example.com www.example.org  # 複数のターゲット
buhin -i sites.txt                     # 1 行に 1 ターゲット。# から後はコメント
cat sites.txt | buhin -i -             # - で標準入力から一覧を読む
```

`buhin <target>` は `buhin scan <target>` の省略形です。ターゲットには、URL、ホスト名、保存したバンドルの
ディレクトリ（[証拠を保存して判定し直す](#証拠を保存して判定し直す)）を渡せます。

既定では、buhin は普通の 1 回の訪問と同じことしかしません。取得するのは次のものです。

- ページ（リダイレクトはたどる）
- ページが参照するスクリプト・スタイルシート・ソースマップ・アイコンと、`/robots.txt`
- ホストと、その登録可能ドメインの DNS レコード
- 接続の TLS 証明書

JavaScript の実行、ページが参照していないパスへの要求、LLM への送信は、
[深さのフラグ](#さらに深く調べる---render--active--ai)で頼んだときだけ行います。

複数のターゲットは並行して調べます（`-c`、既定は 4）。ターゲットごとに時間の上限があります（`--timeout`、
既定は 30 秒）。結果は、ターゲットを渡した順に書き出します。進み具合と警告は標準エラーに出すので、
標準出力には結果だけが出ます。

## テキスト出力の読み方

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

- 1 行目は、最終的な URL、HTTP のステータスコード（または `blocked` / `error`）、使った深さのフラグ、
  かかった時間です。
- 検出は、それぞれの最初のカテゴリーでまとめて表示します。各行は、技術の名前、見つかったときはバージョン、
  確信度（0〜1）、根拠となった最も強い証拠です。
- `implied by wordpress` は、PHP を直接は見ていないことを表します。WordPress のルールが PHP を含意しています。
- `[AI]` の付いた検出は、AI による判定から来たものです。
- `identifiers` には、ページで見つかったアカウントの ID（Google Tag Manager のコンテナ ID など）が並びます。

検出の前の印は、確信度の段階を表します。

| 印 | 段階 | 確信度 | 表示 |
| --- | --- | --- | --- |
| ● | confirmed | 0.9 以上 | 常に表示 |
| ◐ | likely | 0.6 以上 0.9 未満 | 常に表示 |
| ○ | possible | 0.3 以上 0.6 未満 | `-v` のときだけ |

確信度が 0.3 未満の検出はテキストには出ません。JSON にはすべて含まれます。

`-v` を付けると、各検出の下に、すべての証拠と、それが一致したルールのシグナルが並びます
（`wordpress#meta-0` は、ルール `wordpress` のシグナル `meta-0` です）。説明のつかない証拠
（観測したが、どのルールでも説明できなかった事実）も表示します。

色を付けるのは端末に出すときだけです。`NO_COLOR` を設定すると色を消せます。

## JSON 出力

`--json` は、1 ターゲットにつき 1 行の JSON を書きます（JSON Lines）。すべての検出とその証拠、説明のつかない
証拠、警告を常に含みます。中身を絞り込むオプションはありません。

```sh
buhin -i sites.txt --json > results.jsonl
buhin www.example.com --json | jq -r '.technologies[] | [.name, .version // "", .confidence] | @tsv'
```

主なフィールドは次のとおりです。

| フィールド | 中身 |
| --- | --- |
| `status` | `ok`・`blocked`・`error` のどれか。`error` のときは `error` フィールドに理由が入る |
| `target` | 調べた URL |
| `flags` | 使った深さのフラグ |
| `rules` | ルールパックのバージョン。自分のルールを読み込んだときは `+user` が付く |
| `technologies` | 検出。確信度の高い順で、それぞれ `id`・`name`・`categories`・`version`・`cpe`・`confidence`・`source`（`rule`・`implied`・`ai`）・`scope`（`first-party`・`third-party`）・`evidence` を持つ |
| `identifiers` | アカウントの ID と、その種類（`gtm`・`ga4` など） |
| `suppressed` | ルールによって取り下げられた検出と、その理由 |
| `unexplained` | どのルールでも説明できなかった証拠 |
| `warnings` | 調査は止めなかった問題（取得できなかったアセットなど） |
| `ai` | モデルとトークン数。AI が判定したときだけ |

形式の全体は [`schema/result.v1.schema.json`](../schema/result.v1.schema.json) が定め、
[仕様書 §9.1](spec.md#91-json-buhinv1) が説明しています。`--ai` を使わなければ、同じ入力と同じルールからは、
`scanned_at` を除いて常に同じ出力になります。

## 状態と終了コード

| 状態 | 意味 |
| --- | --- |
| `ok` | ページを取得して判定できた |
| `blocked` | サイトがボット対策のチャレンジ（CAPTCHA や JavaScript のチャレンジのページ）を返したか、応答せずに接続をリセットした。対策の製品が分かればそれを報告し、回避は試みない |
| `error` | ページを取得できなかった。DNS の証拠は判定する |

| 終了コード | 意味 |
| --- | --- |
| 0 | すべてのターゲットが `ok` |
| 1 | `blocked` か `error` のターゲットが 1 つ以上ある |
| 2 | 使い方の誤り（知らないフラグなど） |

AI による判定の失敗は警告になるだけで、終了コードは変わりません。

## さらに深く調べる: --render・--active・--ai

3 つの深さのフラグは、普通の訪問を超えたことをします。互いに独立していて、組み合わせられます。

| フラグ | 加わるもの | 代わりに払うもの |
| --- | --- | --- |
| `--render` | ヘッドレスの Chrome / Chromium でページを動かす。バージョンを持つ JavaScript のグローバル変数、ページが送る要求、描画後の DOM、スクリプトが設定した Cookie が取れる | 遅くなる。ブラウザーが要る |
| `--active` | ルールが指定するパス、存在しないパス 1 つ（エラーページを見るため）を要求し、TLS サーバーの JARM 指紋を取る | 普通の訪問者は送らない要求を送る |
| `--ai` | どのルールでも説明できなかった証拠を LLM に送り、技術を特定させる | LLM のプロバイダーにデータを送る。トークンを使う |

### --render

インストール済みの Chrome か Chromium を使います。どちらもなければ、最初の `--render` で Chromium を
キャッシュにダウンロードし、その旨を表示します。ターゲットごとに独立したブラウザーのコンテキストを使い、
ダウンロードと権限の要求は拒否します。クリックやスクロールはしません。ブラウザーの通信はすべて buhin を通るので、
通常の要求と同じ接続先の検査がかかります。

### --active

`--active` は、自分が管理しているか、調べる許可を得たサイトにだけ使ってください。端末で初めて使うときに、
このことの確認を求め、答えを記録します。`robots.txt` の `Disallow` に従い、ルールのパスを要求するのは、
ほかの証拠がすでにその技術を指しているときだけです。認証の回避、脆弱性の試行、パスの総当たりはしません。
`-v` を付けると、送った要求と見送った要求を標準エラーに一覧で出します。

### --ai

`--ai` には、プロバイダーの設定が要ります（[AI による判定の設定](#ai-による判定の設定)）。ルールが検出したものは
変えず、ルールで説明できなかった証拠についての検出を足すだけです。

- 送るもの: 説明のつかない証拠（スクリプトの URL、要求先のホスト、未知のヘッダーと Cookie の名前、
  meta タグ、HTML のコメント）と、スクリプトから取った短い断片（ライセンスのコメントなど）。値は先に
  秘匿化して短くします。ファイル全体は送りません。
- `--ai --dry-run` は、送る内容と推定のトークン数を表示し、何も送りません。
- AI の主張はすべて機械的に検査します。送った証拠を引用していること、既知のカテゴリーであることが条件です。
  スクリプトの断片だけからライブラリーの名前を挙げたときは、npm のレジストリーにその名前のパッケージが
  あることも確かめます。このとき `registry.npmjs.org` に送るのはパッケージ名だけです。
- AI だけによる検出は、確信度が最大 0.6、バージョンは最大でメジャー番号までです。
- 答えは 30 日間キャッシュします。`--no-cache` を付けると、キャッシュを読みも書きもしません。

## ヘッダーを送る

```sh
buhin www.example.com -H 'Cookie: session=...'        # ログインした利用者として見る
buhin www.example.com -H 'Accept-Language: ja'
buhin www.example.com -H 'User-Agent: my-audit/1.0'
```

`-H` は繰り返し指定できます。ヘッダーを送るのはターゲット自身のオリジンだけで、サードパーティのアセットや、
オリジンを離れるリダイレクトには送りません。`-H` で設定した `User-Agent` だけは、すべての要求に使います。

`-H` で渡した値、Cookie の値、`Authorization` ヘッダーは、8 文字以上なら証拠から秘匿化します。
そのため、結果にも保存したバンドルにも出ません。

## 証拠を保存して判定し直す

```sh
buhin www.example.com --save ./bundle        # 証拠を集めて保存する
buhin ./bundle                               # 保存した証拠を、通信せずに判定し直す
buhin -i sites.txt --save ./bundles          # 複数のターゲット: ./bundles/<ホスト名>/
```

バンドルは、1 つのターゲットについて buhin が観測したものをすべて持つディレクトリです。

| ファイル | 中身 |
| --- | --- |
| `manifest.json` | 入力、最終的な URL、日時、使ったフラグ、buhin のバージョン、状態 |
| `evidence.jsonl` | 1 行に 1 件の証拠 |
| `bodies/` | 取得した HTML・スクリプト・スタイルシート |

バンドルを判定すると、`input` と `scanned_at` を除いて元の調査と同じ結果になります。新しいルールを試す、
ルールパックのバージョンを比べる、検出漏れを報告する、といったときに使います。バンドルに対しては
`--render` と `--active` を無視し（警告を出します）、`--ai` は使えます。

Cookie の値、`Authorization` ヘッダー、URL の中の認証情報、トークンらしい文字列、メールアドレスは、
保存する前に秘匿化します。それでも、バンドルにはサイトが返したページやスクリプトが入っています。
共有するときは、サイトの内容そのものとして扱ってください。

## 2 つの結果を比べる

```sh
buhin www.example.com --json > before.json
# ... しばらく後 ...
buhin www.example.com --json > after.json
buhin diff before.json after.json
```

```text
+ Acme Chat 2
- jQuery 3.7.1
~ WordPress 6.4.2 -> 6.5.0
```

`+` は増えた技術、`-` は消えた技術、`~` はバージョンの変化です。確信度だけの変化は差分に含めません。
`--json` を付けると差分を JSON で書きます。終了コードは、差分なしで 0、差分ありで 1、エラーで 2 です。
入力は、それぞれ 1 つの `--json` の結果である必要があります。

## ルール

buhin はルールで技術を検出します。ルールはルールパックにまとめて、バイナリーに組み込んであります。

```sh
buhin version                  # buhin のバージョンと、ルールパックのバージョン・日付
buhin rules update             # 最新のパックをダウンロードし、チェックサムを検証する
buhin rules show wordpress     # buhin が使うとおりのルールと、その出どころ
```

`rules update` は、チェックサムが一致したときだけ新しいパックを入れます。調査のたびに自動で更新することは
ありません。使っているパックが 30 日以上古いと警告します。

自分のルールを足したり、配布されたルールをパッチで変えたりできます。置き場所は `~/.config/buhin/rules/` です。
書き方は[ルールの書き方](rules.md)にあります（英語）。

## AI による判定の設定

AI による判定は、`~/.config/buhin/config.yaml` か環境変数で設定します。API キーはファイルに書かず、
キーを持つ環境変数の名前をファイルに書きます。

Anthropic の場合:

```yaml
ai:
  provider: anthropic
  model: claude-haiku-5-5          # アカウントで使える任意のモデル
  api_key_env: ANTHROPIC_API_KEY
```

OpenAI 互換の API、ゲートウェイ、手元の推論サーバーの場合:

```yaml
ai:
  provider: openai-compatible
  model: your-model-name
  base_url: http://localhost:11434/v1
  api_key_env: OPENAI_API_KEY      # キーの要らないサーバーなら省く
```

この端末にインストールしてサインイン済みの Claude Code か Codex の場合（`claude` か `codex` が `PATH` にあること）:

```yaml
ai:
  provider: claude-code            # または codex
  model: claude-haiku-5-5          # 省略できる。省くと CLI の既定のモデルを使う
```

buhin は `claude -p` か `codex exec` を、道具なしで、空の一時ディレクトリで、CLI に対するあなたの設定（フックや
MCP サーバーなど）を読まずに実行し、出力に道具の使用が見えた時点で、CLI が起動したプロセスごと止めます（Windows では
CLI 自身のプロセスだけを止めます）。問い合わせには CLI 自身のサインインを使い、料金はそのアカウントにかかります。
CLI は問い合わせのたびに自分の指示を足します。この分は `ai` が報告するトークン数に入りますが、`max_input_tokens`
には数えません。Codex の指示は長く、約 12,000 トークンです（Claude Code は約 1,000 トークン）。`model` を省くと、
結果の `ai.model` は Claude Code が報告するモデルになり、Codex では `default` になります。

| キー | 環境変数 | 中身 |
| --- | --- | --- |
| `provider` | `BUHIN_AI_PROVIDER` | `anthropic`、`openai-compatible`、`claude-code`、`codex` のどれか（必須） |
| `model` | `BUHIN_AI_MODEL` | モデルの名前（`claude-code` と `codex` 以外では必須） |
| `api_key_env` | `BUHIN_AI_API_KEY_ENV` | API キーを持つ環境変数（`anthropic` では必須。`claude-code` と `codex` では使わない） |
| `base_url` | `BUHIN_AI_BASE_URL` | API のエンドポイント（`openai-compatible` では必須。`claude-code` と `codex` では使わない） |
| `max_input_tokens` | `BUHIN_AI_MAX_INPUT_TOKENS` | 1 ターゲットあたりに送る証拠の上限 |

環境変数はファイルより優先します。実際に効いている設定は `buhin doctor` で確かめられます。設定がないまま
`--ai` を付けると、設定のしかたを表示し、ルールによる結果だけを出します。

## MCP クライアントから使う

`buhin mcp` は、標準入出力で buhin を MCP サーバーとして動かします。ツールは `scan` の 1 つで、引数は
`url`（URL かホスト名）と `render`（true か false）です。`--json` が書く 1 行を返します。

クライアントの設定は、多くの場合次のようになります。

```json
{
  "mcpServers": {
    "buhin": { "command": "buhin", "args": ["mcp"] }
  }
}
```

Claude Code では `claude mcp add buhin -- buhin mcp` です。

MCP からは、プライベートとループバックの接続先を常に拒否します。`--active` と AI による判定は使えません。

## 設定を確かめる

```sh
buhin doctor
```

```text
browser     /Applications/Google Chrome.app/Contents/MacOS/Google Chrome
rule pack   2026.12.20, built 2026-12-20, 7677 rules (embedded)
user rules  ~/.config/buhin/rules: 1 files, 0 errors, 0 warnings
AI          not configured: set ai.provider (anthropic, openai-compatible, claude-code or codex), ...
```

`doctor` は、`--render` が使うブラウザー、ルールパック、自分のルールの検査結果、実際に効いている AI の設定を
表示します。API キーそのものは表示しません。`claude-code` と `codex` では、CLI の場所と版を表示します。

## buhin が使うファイル

buhin は XDG のベースディレクトリ（`XDG_CONFIG_HOME`・`XDG_DATA_HOME`・`XDG_CACHE_HOME`）に従います。

| パス | 中身 |
| --- | --- |
| `~/.config/buhin/config.yaml` | 設定（AI による判定にだけ要る） |
| `~/.config/buhin/rules/` | 自分のルールとパッチ |
| `~/.config/buhin/rules/proposed/` | AI が提案し、レビューを待っているルール |
| `~/.config/buhin/active-consent` | `--active` の確認の記録 |
| `~/.local/share/buhin/` | `rules update` がダウンロードしたルールパック |
| `~/.cache/buhin/ai/` | AI の答えのキャッシュ |

## 通信のふるまい

- User-Agent は `buhin/<version> (+https://github.com/kechol/buhin)` です。
- ホストごとに、接続数と要求の頻度、1 つの応答の大きさに上限を設けています。
- プライベート・ループバック・リンクローカルのアドレスは拒否します。公開の名前がそうしたアドレスに解決される
  ときや、リダイレクトの先がそうしたアドレスのときも同じです。自分の社内のサイトを調べるときは
  `--allow-private` で外せます。
- `HTTPS_PROXY`・`HTTP_PROXY`・`NO_PROXY` に従います。
- TLS 証明書は検証します。`--insecure` を付けると検証を省き、証明書の問題を `warnings` に記録します。
- 利用状況のデータは送りません。

上限の一覧と値は[仕様書 §4.2](spec.md#42-common-limits) にあります。

## 困ったとき

| 症状 | すること |
| --- | --- |
| ターゲットが `blocked` になる | サイトが buhin にボット対策のチャレンジを返しているか、接続をリセットしています。buhin は回避しません。対策の製品が分かれば報告します |
| `warning: user rule skipped: ...` | 自分のルールのどれかが読み込めていません。`buhin rules check` でエラーを確かめてください |
| ルールパックが古いという警告 | `buhin rules update` を実行してください |
| `--render` で描画に失敗したという警告 | 通常の取得で集めたものから判定します。使っているブラウザーは `buhin doctor` で確かめられます |
| `--ai` で AI が設定されていないと出る | [AI による判定の設定](#ai-による判定の設定)のとおりにプロバイダーを設定し、`buhin doctor` で確かめてください |
| 技術が検出されない、または誤っている | `--save` でバンドルを保存し、ルールを書くかパッチを当てて、そのバンドルで試してください（[rules.md](rules.md)） |
