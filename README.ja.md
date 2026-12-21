# buhin

buhin は、Web サイトが使っている技術を、外からのアクセスだけで特定する CLI です。

[English](README.md)

- **検出には必ず証拠が付きます。** 技術ごとに、一致したルールのシグナル、その根拠となった証拠、
  0〜1 の確信度を示します。
- **既定は普通の訪問と同じです。** 取得するのは、ページ、ページが参照するファイル、DNS レコード、
  TLS 証明書です。JavaScript の実行、パスの探索、LLM への問い合わせには、それぞれフラグが要ります。
- **決定的です。** 判定はルールの照合です。`--ai` を使わなければ、同じ証拠と同じルールからは常に同じ結果に
  なります。生成 AI は `--ai` を付けたときだけ、ルールで説明できなかった証拠にだけ使います。
- **再現できます。** 調べたときの証拠を保存し、あとで通信せずに判定し直せます。
- Go で書いた単一のバイナリーで、ルールパックを組み込んであります。

> buhin は開発中です。挙動は[仕様書](docs/spec.md)（英語）が定めています。

## インストール

macOS と Linux では Homebrew でインストールできます。Go でソースからビルドすることもできます。

```sh
brew install --cask kechol/tap/buhin
# または
go install github.com/kechol/buhin/cmd/buhin@latest
buhin version
```

Windows を含む各環境のアーカイブは[リリース](https://github.com/kechol/buhin/releases)からもダウンロードでき、
`checksums.txt` と照合できます。

`--render` は、インストール済みの Chrome か Chromium を使います。どちらもなければ、最初に使うときに
Chromium をダウンロードします。

## すぐに試す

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
buhin www.example.com -v                # すべての証拠と、一致したルール
buhin www.example.com --json            # 見つけたものすべてを 1 行の JSON で
buhin -i sites.txt -c 8 --json          # ファイルの一覧から多数のサイトを（- で標準入力）
buhin www.example.com --render          # ページの JavaScript も動かす
buhin www.example.com --save ./bundle   # 証拠を保存して……
buhin ./bundle                          # ……通信せずに判定し直す
buhin diff before.json after.json       # 2 回の調査の間で変わったもの
```

ボット対策のチャレンジを返すサイトは `blocked` と報告し、回避は試みません。プライベートとループバックの
アドレスは、`--allow-private` を付けない限り拒否します。終了コードは、すべてのターゲットを調べられたら 0、
`blocked` か失敗したものがあれば 1、使い方の誤りなら 2 です。

## ドキュメント

| 文書 | 内容 |
| --- | --- |
| [ユーザーマニュアル](docs/usage.ja.md)（[English](docs/usage.md)） | 結果の読み方、深さのフラグ、バンドル、AI の設定、MCP、困ったとき |
| [コマンドリファレンス](docs/cli.md)（英語） | すべてのコマンドとフラグ |
| [ルールの書き方](docs/rules.md)（英語） | 自分のルールの追加と、配布されたルールへのパッチ |
| [仕様書](docs/spec.md)（英語） | 正確な挙動・上限・形式と、アーキテクチャ |
| [コントリビューションの手引き](CONTRIBUTING.md)（英語） | 開発環境、テスト、変更の送り方 |
| [セキュリティポリシー](SECURITY.md)（英語） | 脆弱性の報告 |
| [変更履歴](CHANGELOG.md)（英語） | リリースごとの変更 |

## ルール

buhin には、[webappanalyzer](https://github.com/enthec/webappanalyzer) の技術定義から変換したルール
（変換したことは `NOTICE` に記載）と、buhin 独自のルールをまとめたルールパックが入っています。
`buhin rules update` は新しいパックを取得し、チェックサムを検証します。自分のルールとパッチは
`~/.config/buhin/rules/` に置きます。[ルールの書き方](docs/rules.md)を参照してください。

## ライセンス

GPL-3.0-only。`LICENSE` と `NOTICE` を参照してください。
