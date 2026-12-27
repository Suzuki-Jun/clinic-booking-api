# clinic-booking-api

クリニック全体を対象とした**順番待ち制（整理券方式）**の予約バックエンドAPI。
Go（Gin + pgx/v5）と PostgreSQL を用い、**DDD 4層アーキテクチャ**で設計・実装しています。

> 本リポジトリは Go での DDD 設計・バックエンド API 実装の学習・検証を目的としたサンプルプロジェクトです。

詳細な仕様は [docs/spec.md](./docs/spec.md) を参照してください。

## アーキテクチャ（DDD 4層構成）

```text
cmd/api/main.go               # エントリポイント・DI接続・グレースフルシャットダウン
internal/
├── config/                   # 環境変数読み込み
├── domain/                   # ドメイン層（Ticket集約・値オブジェクト・PatientIDValidator・認証ドメイン定義）
├── application/              # アプリケーション層（ユースケース・TransactionManager抽象化・DTO）
├── infrastructure/           # インフラ層（PostgreSQLリポジトリ・Firebase Auth検証・TxManager・JSTClock）
└── presentation/http/        # プレゼンテーション層（Ginルーター・認証ミドルウェア・ハンドラー）
migrations/001_init.sql       # PostgreSQL 初期スキーマ（daily_counters, tickets）
test/e2e/api_test.go          # API全体のE2Eシナリオテスト
```

## 起動手順

### 1. PostgreSQL の起動（Docker Compose）

```bash
docker compose up -d --wait
```

初回起動時に `migrations/001_init.sql` が自動適用されます。

### 2. APIサーバの起動

デフォルトでは `localhost:5432` の開発用 PostgreSQL に接続し、ポート `8080` で待ち受けます。
管理APIの認証に Firebase Authentication を使うため、`FIREBASE_PROJECT_ID` の指定が必須です（設定例は `.env.example` を参照）。

```bash
# 本番/検証の Firebase プロジェクトを使う場合（ADC / GOOGLE_APPLICATION_CREDENTIALS で認証）
FIREBASE_PROJECT_ID="your-firebase-project-id" go run ./cmd/api

# ローカルの Firebase Auth Emulator を使う場合（GCP 認証情報不要）
FIREBASE_PROJECT_ID="demo-clinic-booking" \
FIREBASE_AUTH_EMULATOR_HOST="localhost:9099" \
go run ./cmd/api
```

## テストの実行

```bash
# 全単体テスト + インメモリE2Eテスト
go test -v ./...

# PostgreSQL を使った統合テスト & E2Eテストも実行する場合
# （複数パッケージが同じテストDBを共有するため -p 1 で順次実行）
TEST_DATABASE_URL="postgres://clinic:clinic_password@localhost:5432/clinic_booking?sslmode=disable" go test -v -p 1 ./...
```

## ローカル Git フック & テストタスク（Lefthook）

[lefthook.yml](./lefthook.yml) により、`git commit` / `git push` 時の自動チェックと、DB込みテストのワンコマンド実行を行えます。

### セットアップ

```bash
# lefthook のインストール（Go 経由）
go install github.com/evilmartians/lefthook@latest

# Git フックを有効化
lefthook install
```

### 定義されているフック・タスク

- **`pre-commit`**（`git commit` 時に自動実行）：ステージされた `.go` ファイルの `gofmt` チェック、`go vet ./...`
- **`pre-push`**（`git push` 時に自動実行）：DB不要の単体テスト（`go test -count=1 ./...`）
- **`test`**（手動実行）：Docker で PostgreSQL を起動し、統合テスト・E2Eテストを含めて一括実行

```bash
lefthook run test
```

## APIエンドポイント一覧と動作確認例

| メソッド | パス | 認証 | 説明 |
| --- | --- | --- | --- |
| `GET` | `/health` | 不要 | ヘルスチェック |
| `GET` | `/api/queue/status` | 不要 | 当日の待ち人数・呼び出し中番号・受付状態を確認（`?session=morning\|afternoon`） |
| `POST` | `/api/tickets` | 不要 | 順番待ち受付（整理番号発行、`session` 省略時は受付中の区分へ自動割当） |
| `GET` | `/api/tickets/:id` | 不要 | 自分のチケット状態・待ち人数を確認 |
| `POST` | `/api/tickets/:id/cancel` | 不要 | 待機中のチケットをキャンセル |
| `GET` | `/api/admin/sessions` | 必須 (`role: admin`) | 午前診・午後診の受付状態一覧を取得（`?date=YYYY-MM-DD`） |
| `POST` | `/api/admin/sessions/open` | 必須 (`role: admin`) | 指定診療区分の受付を開始（`{"session":"morning"}`） |
| `POST` | `/api/admin/sessions/close` | 必須 (`role: admin`) | 指定診療区分の受付を終了（`{"session":"morning"}`） |
| `GET` | `/api/admin/tickets` | 必須 (`role: admin`) | 受付一覧を取得（`?date=YYYY-MM-DD&session=...&status=...`） |
| `POST` | `/api/admin/tickets/next` | 必須 (`role: admin`) | 次の待機中患者を呼び出す（`{"session":"morning"}` 任意） |
| `PATCH` | `/api/admin/tickets/:id/status` | 必須 (`role: admin`) | ステータス更新（`done` / `no_show` 等） |

### `curl` での動作確認フロー

```bash
# 1. ヘルスチェック
curl -s http://localhost:8080/health

# 2. 受付スタッフが午前診の受付を開始（Custom Claim に role: "admin" を持つ Firebase ID トークンが必要）
curl -s -X POST http://localhost:8080/api/admin/sessions/open \
  -H "Authorization: Bearer <FIREBASE_ID_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"session":"morning"}'

# 3. 患者が順番待ち登録（診察券番号: 半角数字 1〜20桁）
curl -s -X POST http://localhost:8080/api/tickets \
  -H "Content-Type: application/json" \
  -d '{"patient_id":"0000123456"}'

# 4. 現在の待ち状況確認
curl -s http://localhost:8080/api/queue/status

# 5. 受付スタッフが次の患者を呼び出す
curl -s -X POST http://localhost:8080/api/admin/tickets/next \
  -H "Authorization: Bearer <FIREBASE_ID_TOKEN>"

# 6. 受付スタッフが診察完了に更新（<TICKET_ID> を登録時の id に置換）
curl -s -X PATCH http://localhost:8080/api/admin/tickets/<TICKET_ID>/status \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer <FIREBASE_ID_TOKEN>" \
  -d '{"status":"done"}'

# 7. 当日の受付一覧確認
curl -s "http://localhost:8080/api/admin/tickets?session=morning" \
  -H "Authorization: Bearer <FIREBASE_ID_TOKEN>"
```
