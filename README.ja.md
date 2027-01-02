# DroidShadow

<p align="center">
  <a href="README.md">English</a> ·
  <a href="README.zh-CN.md">简体中文</a> ·
  <strong>日本語</strong> ·
  <a href="README.fr.md">Français</a>
</p>

[![Release](https://img.shields.io/github/v/release/himanzero/DroidShadow)](https://github.com/himanzero/DroidShadow/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/himanzero/DroidShadow/total)](https://github.com/himanzero/DroidShadow/releases)
[![Stars](https://img.shields.io/github/stars/himanzero/DroidShadow?style=flat)](https://github.com/himanzero/DroidShadow/stargazers)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Linux%20%7C%20Windows%20%7C%20Android-blue.svg)](#%E3%83%AA%E3%83%AA%E3%83%BC%E3%82%B9%E3%83%91%E3%83%83%E3%82%B1%E3%83%BC%E3%82%B8%E3%81%AE%E4%B8%AD%E8%BA%AB)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

![DroidShadow Social Preview](docs/assets/social-preview.png)

**DroidShadow** は、無料・オープンソース・**root 化不要**の Android スマートフォン向け暗号化バックアップツールです。お使いのパソコン（**macOS / Linux / Windows**）や外付け SSD に置く、プライベートな「ローカル Time Machine」のように使えます。

- **クラウド不要・root 不要**：写真、動画、ファイル、連絡先、SMS、通話履歴、カレンダーをローカルの暗号化ボールト（Vault）に保存し、あなたのパスフレーズだけで復号できます。
- **高速な増分バックアップ**：重複するファイルや変更されていないデータブロックは 1 回だけ保存されるため、容量を節約でき、2 回目以降のバックアップも高速です。
- **ブラウザ＆スマホ両対応**：パソコンのブラウザ上で過去のスナップショット閲覧、写真・動画・PDF のプレビュー、連絡先（`.vcf` / `.csv`）のエクスポートや復元が可能。スマホアプリを入れれば Wi-Fi 経由の自動バックアップも行えます。

---

## リリースパッケージの中身

[**GitHub Releases**](https://github.com/himanzero/DroidShadow/releases/latest) からお使いの OS 向けアーカイブをダウンロードしてください。公式の `adb` とスマホ用 APK はあらかじめ同梱されているため、**開発環境の構築や手動での APK コピーは不要で、そのまま使えます**。

| プラットフォーム | ダウンロードファイル | 同梱されているもの | 実際に起動するもの |
| :--- | :--- | :--- | :--- |
| **macOS** | `DroidShadow-v*-macos-*.zip` | `DroidShadow.app`（サーバー、Web UI、同梱 `adb`、Companion APK を内蔵）、`ADB_NOTICE.txt` | **`DroidShadow.app` をダブルクリック**（メニューバーに常駐し、ブラウザで操作画面が開きます）。 |
| **Windows** | `DroidShadow-v*-windows-amd64.zip` | `droidshadow.exe`、`adb.exe`、`AdbWinApi.dll`、`AdbWinUsbApi.dll`、`DroidShadow-*.apk`、`ADB_NOTICE.txt` | **`droidshadow.exe` をダブルクリック**。`adb.exe` と `.dll` ファイルは同じフォルダに残してください。 |
| **Linux** | `DroidShadow-v*-linux-amd64.tar.gz` | `droidshadow`、`adb`、`DroidShadow-*.apk`、`ADB_NOTICE.txt` | **`./droidshadow` を実行**。`adb` は同じフォルダに残してください。 |
| **Android（単体）** | `DroidShadow-v*.apk` | スマホ用コンパニオンアプリ本体 | PC に接続せずスマホ単体で直接インストール・更新したい場合のみ必要です。 |

> **ヒント**：`DroidShadow-*.apk` を手動でスマホへ転送する必要はありません。PC 側を起動してスマホを接続した後、Web UI の **Install Phone App**（スマホアプリをインストール）をクリックするだけで自動インストールできます。

---

## クイックスタート（3 ステップ）

1. **PC 側を起動する**
   - 解凍したフォルダから `DroidShadow.app`（macOS）、`droidshadow.exe`（Windows）、または `./droidshadow`（Linux）を開きます。
   - 既定のブラウザが自動で開きます。（macOS ではメニューバーのアイコンからいつでも画面を開いたり、Finder でボールトを表示したり、安全に終了したりできます。）
2. **暗号化ボールト（Vault）を作成またはロック解除する**
   - バックアップの保存先フォルダ（既定：`~/DroidShadowVault`、外付け SSD も可）を選び、強力なパスフレーズを設定します。
   - パスフレーズがディスクに保存されることは一切ありません。あなただけがデータを復号できます。
3. **スマートフォンを接続する**
   - **方法 1（USB ケーブル）**：スマホで「USB デバッグ」を有効にし（Web UI の盾アイコンや USB ステータスから手順ガイドを確認できます）、ケーブルで接続します。
   - **方法 2（Wi-Fi ADB）**：Android 11 以降で「ワイヤレス デバッグ」を有効にし、Web UI の **Wi-Fi ADB** から 6 桁のペアリングコードで接続します。
   - **方法 3（USB 不要の完全ワイヤレス）**：スマホアプリをインストールし、Web UI の **mTLS QR** コードをスキャンしてペアリングします。普段のバックアップに USB ケーブルも開発者オプションも不要です。

---

## 使い分けガイド（PC のみ vs スマホアプリ併用）

### 1. PC 側だけを使う場合（スマホアプリ未インストール）

スマホにアプリを入れなくても、USB または Wi-Fi ADB で接続すれば PC 側から主要なバックアップと管理を行えます。

- **バックアップできるもの**：
  - **共有ストレージ（`/sdcard`）**：写真、動画、ダウンロード、ドキュメント、音楽、各種アプリが書き出したファイル。
  - **インストール済みアプリ一覧**：インストールされているアプリ名・バージョン・インストーラー情報（容量を圧迫する APK 本体は保存しません）。
  - **端末のハードウェア / OS 情報**、および（任意で）**ホーム画面のレイアウト**。
- **PC 側でできること**：
  - タイムライン形式でスナップショットを閲覧し、ブラウザ上で写真・動画・音声・PDF・テキストをプレビュー、または `.zip` でダウンロード。
  - スマホへのファイル復元（既存ファイルを上書きしない **セーフサンドボックス** `/sdcard/DroidShadow_TestRestore/` へのテスト復元にも対応）。
  - 一時ファイルを作らずにメモリ上でバックアップの整合性を検証できます。
- **PC のみ利用時の制限**：root 権限なしの `adb` はシステム保護領域にアクセスできないため、**PC 側だけでは連絡先、SMS、通話履歴、カレンダーをバックアップできません**。

### 2. スマホアプリを入れた場合：3 つのバックアップ方法の違い

スマホに **DroidShadow** アプリを入れると、個人データのバックアップやワイヤレス自動実行が可能になります。バックアップの開始方法には 3 通りあり、違いは次のとおりです。

| 比較項目 | PC 側からバックアップ<br>*（PC 画面で開始）* | スマホ側から「ワイヤレスバックアップ (`mTLS`)」<br>*（スマホで開始）* | スマホ側から「PC ADB バックアップを実行」<br>*（スマホから遠隔トリガー）* |
| :--- | :--- | :--- | :--- |
| **仕組み** | PC が USB（100% 有線）または Wi-Fi ADB で取得。LAN `mTLS` ペアリング済みなら**スマートハイブリッド同期**が `/sdcard` と個人データを高速 LAN `mTLS` で先に転送し、`Android/data`・`obb`・アプリ一覧・ホーム画面のみ限定 Wi-Fi ADB で 1 つの原子スナップショットに統合。 | スマホアプリがファイルをスキャンし、暗号化して Wi-Fi で PC へ直接送信。 | **スマホをリモコンとして使い**、PC 側に完全（またはハイブリッド）ADB バックアップを実行させる。 |
| **USB / 開発者オプションは必要？** | 必要（USB デバッグ または ワイヤレスデバッグ）。 | **不要**（最初に **mTLS QR** を 1 回スキャンするだけ）。 | 必要（PC とスマホが USB または Wi-Fi ADB で接続済みであること）。 |
| **共有ストレージ (`/sdcard`)** | ✅ 対応 | ✅ 対応（除外ルールは PC と双方向同期） | ✅ 対応 |
| **連絡先・SMS・通話履歴・カレンダー** | ⚠️ スマホアプリまたは Web UI の **Personal Data** から同期 | ✅ **対応（自動でまとめてバックアップ）** | ⚠️ スマホ側の個人データ同期と併用 |
| **`Android/data`・`obb` / アプリ一覧** | ✅ 対応 *（OS の制限範囲内）* | ❌ Android サンドボックス制限により不可<br>*（ただしサーバー側で前回の ADB ベースラインを自動保持）* | ✅ 対応 *（OS の制限範囲内）* |
| **ホーム画面レイアウト** | ✅ 任意で取得可能 | ❌ 非対応 | ✅ 任意で取得可能 *（ボタン直下のチェックボックスで指定）* |
| **バックグラウンド定期自動バックアップ** | ❌ 手動（または CLI の cron） | ✅ **対応**（`6h` / `12h` / `24h`、Wi-Fi 接続時・充電中限定も可） | ❌ 1 回ごとの手動トリガー |
| **おすすめの用途** | 初回フルバックアップ、USB での大容量動画転送、アプリ一覧の記録。 | **手間いらずの毎日自動バックアップ**（就寝中の充電＋Wi-Fi で写真と連絡先・SMS を同期）。 | PC を起動して Wi-Fi ADB を繋いだまま、ソファからスマホ操作だけで完全な ADB バックアップを走らせたいとき。 |

![DroidShadow Android Companion App](docs/assets/android-companion.png)

### 3. データの復元方法

- **ファイル・フォルダ**：PC のローカルフォルダへ復元、`.zip` としてダウンロード、またはスマホの `/sdcard` へ直接書き戻し（スキップ / 上書き / ワンクリック削除可能な **セーフサンドボックス** `/sdcard/DroidShadow_TestRestore/` を選択可能）。
- **連絡先・SMS・通話履歴・カレンダー**：スマホアプリの **Restore** タブ（または Web UI の **Personal Data** タブ）から重複なしで復元可能。連絡先は `.vcf`（vCard 3.0）や `.csv` で書き出して他の Android や iPhone にインポートすることもできます。

---

## Web UI プレビュー

8 言語（日本語、English、简体中文、繁體中文（香港 / 台灣）、한국어、Français、Español）と **10 種類の厳選ライト / ダークカラーテーマ**（**Prism Pearl**、**Bauhaus Gallery**、**Monet Waterlily**、**Kyoto Matcha**、**Terracotta Sun**、**Prism Twilight**、**Nordic Fjord**、**Tokyo Cyber**、**Velvet Rose**、**Espresso Gold**）を内蔵しています：

| Prism Twilight（ダーク） | Prism Pearl（ライト） |
| :---: | :---: |
| ![Web UI Prism Twilight](docs/assets/webui-twilight.png) | ![Web UI Prism Pearl](docs/assets/webui-pearl.png) |

---

## よくある質問（FAQ）

- **複数のスマホを同じボールトにバックアップできますか？**
  はい。各スナップショットには端末識別情報が付与され、スマホアプリの設定から PC で検証済みのハードウェア `device_id` を紐づけることもできるため、同じ機種のスマホを 2 台使ってもデータが混ざることはありません。
- **一部の 5G メッセージ（RCS）や銀行の認証 SMS がバックアップされないのはなぜですか？**
  root 化されていない Android では、サードパーティアプリが読み取れるのは標準の `content://sms` のみです。キャリアの 5G/RCS チャットや一部メーカーが保護している OTP 認証 SMS は OS の隔離領域にあるため読み取れません。
- **ワイヤレス `mTLS` バックアップで `Android/data` や `Android/obb` が読めないのはなぜですか？**
  Android の仕様上、通常アプリは root や ADB なしでこれらにアクセスできません。DroidShadow はワイヤレススナップショット作成時に直近の ADB バックアップから `Android/data` と `Android/obb` のベースラインを自動的に引き継ぐため、履歴から消えることはありません。
- **ボールトのパスフレーズを忘れたらどうなりますか？**
  **バックドアやパスワードリセット機能はありません。** パスフレーズはメモリ上で暗号鍵を導出するためだけに使われ、どこにも保存されません。パスワードマネージャー等で厳重に保管してください。

---

## 上級者・開発者向け情報

<details>
<summary><strong>CLI の使い方（サーバー起動 / スクリプト / 自動化）</strong></summary>

```bash
# 0. CLI からローカルサーバーを起動（Web UI + HTTP API + /mcp + LAN mTLS :8766）
./droidshadow desktop                                     # 起動してブラウザを自動で開く（単一インスタンス）
./droidshadow serve                                       # 127.0.0.1:8765 で起動（Web UI でボールトを解錠）
./droidshadow serve --addr 127.0.0.1:8765 --no-ui         # API + /mcp のみ（--token <秘密鍵> / --tls-addr off 指定可）

# 1. 稼働中サーバーと接続端末を JSON で確認（スクリプト・AI エージェント向け）
./droidshadow status --json
./droidshadow devices --json
./droidshadow snapshots --json                            # 稼働中・解錠済みのデスクトップサーバーへ自動接続

# 2. 暗号化ボールトを初期化
export DROIDSHADOW_PASSWORD="your-strong-passphrase"
./droidshadow init --repo ~/Backups/MyPhone.shadowrepo

# 3. 初回フルまたは増分 USB / Wi-Fi ADB バックアップを実行
./droidshadow backup-adb --repo ~/Backups/MyPhone.shadowrepo

# 4. PC 上のローカルディレクトリも同じ暗号化ボールトへバックアップ
./droidshadow backup-dir --repo ~/Backups/MyPhone.shadowrepo --src ~/Documents/Notes

# 5. ディスク上のボールトからスナップショット一覧を表示
./droidshadow snapshots --repo ~/Backups/MyPhone.shadowrepo --json

# 6. インストール済みアプリ一覧や端末情報を JSON でエクスポート
./droidshadow export-structured --repo ~/Backups/MyPhone.shadowrepo --kind installed_apps

# 7. 指定ボールトを事前解錠してサーバーを起動
./droidshadow serve --repo ~/Backups/MyPhone.shadowrepo --addr 127.0.0.1:8765

# 8. 最新スナップショットをローカルディレクトリへ復元
./droidshadow restore --repo ~/Backups/MyPhone.shadowrepo --snapshot latest --dest ~/RestoredPhone

# 9. メモリ上でボールトやスナップショットの整合性を検証（ディスク書き込みなし）
./droidshadow verify --repo ~/Backups/MyPhone.shadowrepo
./droidshadow verify --repo ~/Backups/MyPhone.shadowrepo --snapshot latest --json

# 10. 古いスナップショットを削除し、未参照チャンクを整理
./droidshadow gc --repo ~/Backups/MyPhone.shadowrepo --keep-last 5
```

Windows PowerShell の場合は `./droidshadow` を `.\droidshadow.exe` に、環境変数を `$env:DROIDSHADOW_PASSWORD = "your-strong-passphrase"` に置き換えてください。

</details>

<details>
<summary><strong>AI エージェント連携（内蔵 MCP HTTP / Stdio サーバー & JSON CLI）</strong></summary>

DroidShadow は依存関係ゼロの純 Go 製 **Model Context Protocol (MCP)** サーバーを内蔵し、**ループバック限定 Streamable HTTP（`http://127.0.0.1:8765/mcp`、推奨・パス非依存）** と **stdio（`droidshadow mcp`）** の両方、および自動接続型 JSON CLI（`droidshadow status --json`、`droidshadow devices --json`、`droidshadow snapshots --json`）に対応しており、**Claude Desktop・Claude Code・Cursor・Windsurf・Antigravity・Codex** などから安全に操作できます。

- **ワンクリック設定**：DroidShadow の **設定 → ローカル AI エージェント連携** から **MCP HTTP**・**MCP Stdio**・**Claude Code CLI** の設定をコピーできます。Stdio 向けにはアプリ専用設定ディレクトリ内に固定シンボリックリンク（`os.UserConfigDir()/DroidShadow/bin/droidshadow`、システム `PATH` 汚染なし）を自動維持し、AI アクセスをオフにすると自動削除されます。
- **L0–L3 段階的プライバシー保護**：
  - **L0 読み取り専用**：ステータス、接続 ADB／ペアリング済み mTLS 端末、スナップショット統計、ファイルパス検索、ゼロディスク検証、読み取り専用 GC プレビュー（個人情報なし）。
  - **L1 安全な操作**：増分 ADB バックアップ、コンパニオン同期、Wi-Fi ADB 再接続、除外ルール、ローカル（上書き禁止 `skip`＋システム/認証ディレクトリ拒否）または安全サンドボックス（`/sdcard/DroidShadow_TestRestore/`）への書き出し。
  - **L2 個人データ（既定でオフ）**：カテゴリ別に明示許可した場合のみ上限 50 件の検索を許可し、SMS 認証コード（OTP）は常に強制マスクされます。
  - **L3 手動専用**：ボールト解錠（パスフレーズ）、スナップショット削除、実 GC、`/sdcard` 上書き復元、ペアリング解除は AI に公開されません。
- **ポータブル Agent Skill**：[integrations/agent-skill/SKILL.md](integrations/agent-skill/SKILL.md) を参照してください。

</details>

<details>
<summary><strong>ソースからのビルド（Go / React Web UI / macOS アプリ / Android APK）</strong></summary>

**前提環境**：Go 1.27+、Node.js 22+（`web/` を再ビルドする場合）、Android Platform Tools (`adb`)、および JDK 17+ / Android SDK Platform 36（`android/` をビルドする場合）。

- **Web UI のビルド**：
  ```bash
  cd web && npm install && npm run build
  ```
- **サーバーバイナリのビルド**：
  ```bash
  cd server && go build -o ./bin/droidshadow ./cmd/droidshadow
  ./bin/droidshadow
  ```
- **macOS メニューバーアプリ**（Xcode Command Line Tools が必要）：
  ```bash
  ./scripts/build_macos_app.sh [--adb /path/to/adb]
  open build/DroidShadow.app
  ```
- **Android コンパニオン APK**：
  ```bash
  ./scripts/build_android_apk.sh --debug             # Debug APK をビルド
  ./scripts/build_android_apk.sh --debug --install   # ビルドして adb でインストール
  ./scripts/build_android_apk.sh --init-keystore     # 署名用キーストアを作成（初回のみ）
  ./scripts/build_android_apk.sh --release           # 署名済み Release APK をビルド
  ```

</details>

<details>
<summary><strong>リポジトリ構成と技術ドキュメント</strong></summary>

```text
DroidShadow/
├── android/               # Android コンパニオンアプリ (Kotlin + Jetpack Compose)
├── integrations/          # ポータブル AI エージェント Skill (SKILL.md)
├── docs/
│   ├── ARCHITECTURE.md         # システム構成マップとモジュール責務
│   ├── ROADMAP.md              # 現在の焦点・ステージ一覧・次のアクション
│   ├── SECURITY_BOUNDARIES.md  # 信頼境界・暗号・権限・復旧ドリル規約
│   ├── PROTOCOL.md             # HTTP/mTLS v1 同期プロトコル仕様
│   └── VERIFICATION.md         # テスト・多言語整合・復旧ドリル基準
├── key_decisions/              # モジュール別 ADR（key_decisions/INDEX.md 参照）
├── dev_logs/                   # 時系列のマイルストーン開発ログ
├── macos/                      # ネイティブ macOS メニューバーホスト (Swift / AppKit)
├── scripts/                    # パッケージングスクリプト (macOS .app / Android APK)
├── server/                     # Go サーバー (FastCDC リポジトリ、ADB 転送、HTTP API、内蔵 Web UI)
└── web/                        # React 19 + TypeScript + Vite Web UI
```

- [システム構成マップ (英語)](docs/ARCHITECTURE.md)
- [アクティブ・ロードマップ (英語)](docs/ROADMAP.md)
- [セキュリティ・リスク境界 (英語)](docs/SECURITY_BOUNDARIES.md)
- [HTTP v1 同期プロトコル仕様 (英語)](docs/PROTOCOL.md)
- [検証・ドリル一覧 (英語)](docs/VERIFICATION.md)
- [アーキテクチャ決定記録一覧 ADR (英語)](key_decisions/INDEX.md)

</details>

---

## 今後の予定

- 任意の Shizuku 連携（`Android/data`・`Android/obb` 対応）および Windows / Linux ネイティブのシステムトレイ対応（詳細は [docs/ROADMAP.md](docs/ROADMAP.md) 参照）。

## ライセンス

本プロジェクトは [MIT License](LICENSE) のもとで公開されています。
