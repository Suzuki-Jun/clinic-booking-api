# クリニック順番待ち予約API（MVP仕様書）

## 1. 概要・MVPスコープ

クリニック全体を対象とした**順番待ち制（整理券方式）**のバックエンドAPI。

### MVPに含めるもの
- 患者向け：待ち状況の確認、順番待ち受付（整理番号発行）、自分の番号・待ち人数確認、キャンセル
- 管理（受付スタッフ）向け：当日の受付一覧確認、次の患者の呼び出し、診察完了・不在などのステータス更新
- 管理者認証・認可：Firebase Authentication の ID トークン検証および Custom Claim（`role: "admin"`）による `/api/admin/*` の保護
- 午前診・午後診の区分（`morning` / `afternoon`）と受付開始・終了の開閉制御（同時オープン不可）
- 診療区分単位（`Asia/Tokyo` の日付 × `morning` / `afternoon` ごと）で整理番号を `1` から連番採番
- 受付終了時は新規受付のみ拒否し、受付済み患者の呼び出し・キャンセル・ステータス更新は継続可能
- PostgreSQL を用いたデータ永続化（同時アクセスでも番号が重複しない採番・呼び出し）

### 将来拡張
- 患者向け認証（必要に応じて）
- 医師ごと・診療科ごとのキュー分離
- 呼び出し通知（メール・LINE・SMS等）

---

## 2. 技術スタック・アーキテクチャ（DDD 4層構成）

- **言語**: Go 1.27+
- **Webフレームワーク**: Gin (`github.com/gin-gonic/gin`)
- **DB**: PostgreSQL 18（Docker Compose）
- **DBドライバ**: `pgx/v5` (`pgxpool`)
- **認証基盤**: Firebase Authentication（`firebase.google.com/go/v4/auth`）

依存の方向は常に **外側 → 内側（`domain`）** とし、`domain` 層は Gin や `pgx` などの外部ライブラリに一切依存しない。

```text
.
├── cmd/api/main.go                      # エントリポイント・DI・サーバ起動
├── docs/spec.md                         # 本仕様書
├── migrations/                          # SQLマイグレーション
├── internal/
│   ├── config/                          # 環境変数読み込み
│   ├── domain/                          # ドメイン層（純粋なGo・ビジネスルール）
│   │   ├── clock.go                     # 現在時刻取得インターフェース
│   │   ├── auth/
│   │   │   ├── identity.go              # Role（admin判定）・Identity 値オブジェクト
│   │   │   ├── verifier.go              # TokenVerifier インターフェース
│   │   │   └── errors.go                # 認証・認可ドメインエラー
│   │   └── ticket/
│   │       ├── ticket.go                # 集約ルート / Entity（Call, Cancel, Complete, MarkNoShow）
│   │       ├── value_objects.go         # Value Object（TicketID, QueueDate, TicketNumber, PatientID, Status）
│   │       ├── patient_id_validator.go  # PatientIDValidator（クリニックごとの診察券番号ポリシー）
│   │       ├── repository.go            # Repository インターフェース
│   │       └── errors.go                # ドメインエラー
│   ├── application/                     # アプリケーション層（ユースケース・Tx制御）
│   │   ├── tx.go                        # TransactionManager インターフェース
│   │   └── ticket/
│   │       ├── usecase.go               # ユースケース（Register, Cancel, CallNext 等）
│   │       └── dto.go                   # 入出力DTO
│   ├── infrastructure/                  # インフラ層（技術的詳細の実装）
│   │   ├── auth/
│   │   │   └── firebase_verifier.go     # Firebase Auth SDK による TokenVerifier 実装
│   │   ├── postgres/
│   │   │   ├── db.go                    # pgxpool 接続管理
│   │   │   ├── tx_manager.go            # TransactionManager 実装
│   │   │   └── ticket_repository.go     # domain/ticket.Repository 実装
│   │   └── clock/
│   │       └── jst_clock.go             # domain.Clock 実装（Asia/Tokyo）
│   └── presentation/                    # プレゼンテーション層（HTTP / Gin）
│       └── http/
│           ├── router.go                # ルーティング定義
│           ├── auth_middleware.go       # RequireAdmin 認証・認可ミドルウェア
│           ├── ticket_handler.go        # 患者・管理ハンドラー
│           └── response.go              # JSONレスポンス・エラーマッピング
├── compose.yaml                         # PostgreSQL開発環境
└── go.mod
```

### DDD設計方針
- **集約ルート（Aggregate Root）**: `Ticket` を集約ルートとする。1日の全チケットを1集約（`DailyQueue`）にすると同時受付時のロック競合が大きくなるため、整理番号の連番整合性は DB の日別採番テーブル（`daily_counters`）と一意制約で担保する。
- **値オブジェクト（Value Object）**: `TicketID`, `QueueDate`, `TicketNumber`（1以上）, `PatientID`, `Status` に不変条件とバリデーションを閉じ込める。
- **ドメインポリシー（Policy / Validator）**: 診察券番号（`PatientID`）の形式はクリニックごとに異なるため、`PatientIDValidator` インターフェースで抽象化する。標準実装として `NumericPatientIDValidator`（半角数字 1〜20桁）を提供する。
- **二重受付防止ルール**: 同一受付日に同じ `patient_id` でアクティブなチケット（`waiting` または `called`）が既に存在する場合、新規受付を拒否する（`409 Conflict`）。DB層でも部分一意インデックスで同時実行時の重複を防止する。
- **ドメインメソッド**: 状態遷移ルール（`Call`, `Cancel`, `Complete`, `MarkNoShow`）は `Ticket` エンティティ自身が持ち、不正な遷移時はドメインエラーを返す。
- **アプリケーション層**: ドメインロジックを持たず、トランザクション境界の制御とリポジトリ／エンティティの協調（オーケストレーション）に専念する。

---

## 3. データモデル（PostgreSQL）

### `reception_sessions`（診療区分・受付開閉テーブル）
同日に `open` 状態の診療区分は部分ユニークインデックスで最大1つに制限する。

| カラム名 | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| `queue_date` | `DATE` | `PRIMARY KEY (queue_date, session_type)` | 受付日（`Asia/Tokyo`） |
| `session_type` | `VARCHAR(20)` | `NOT NULL` (`morning` / `afternoon`) | 診療区分 |
| `status` | `VARCHAR(20)` | `NOT NULL` (`open` / `closed`) | 受付状態 |
| `opened_at` | `TIMESTAMPTZ` | NULL許容 | 受付開始日時 |
| `closed_at` | `TIMESTAMPTZ` | NULL許容 | 受付終了日時 |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | 更新日時 |

- 部分ユニークインデックス（同時オープン防止）: `UNIQUE INDEX uq_reception_sessions_one_open_per_day ON reception_sessions (queue_date) WHERE status = 'open'`

### `daily_counters`（日別・診療区分別採番テーブル）
同時リクエストでも整理番号が重複しないように、`INSERT ... ON CONFLICT DO UPDATE ... RETURNING` で原子的に採番する。

| カラム名 | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| `queue_date` | `DATE` | `PRIMARY KEY (queue_date, session_type)` | 受付日（`Asia/Tokyo`） |
| `session_type` | `VARCHAR(20)` | `NOT NULL` (`morning` / `afternoon`) | 診療区分 |
| `last_number` | `INTEGER` | `NOT NULL` | その診療区分の最新採番値 |

### `tickets`（受付チケットテーブル）

| カラム名 | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| `id` | `UUID` | `PRIMARY KEY` | チケットID |
| `queue_date` | `DATE` | `NOT NULL` | 受付日（`YYYY-MM-DD`） |
| `session_type` | `VARCHAR(20)` | `NOT NULL` (`morning` / `afternoon`) | 診療区分 |
| `ticket_number` | `INTEGER` | `NOT NULL` | 診療区分ごとの整理番号（1始まり） |
| `patient_id` | `VARCHAR(64)` | `NOT NULL` | 診察券番号（形式は `PatientIDValidator` で検証、標準は半角数字 1〜20桁） |
| `status` | `VARCHAR(20)` | `NOT NULL` | 状態（後述） |
| `created_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | 作成日時 |
| `updated_at` | `TIMESTAMPTZ` | `NOT NULL DEFAULT NOW()` | 更新日時 |

- ユニーク制約: `UNIQUE (queue_date, session_type, ticket_number)`
- 部分ユニークインデックス（二重受付防止）: `UNIQUE INDEX uq_tickets_active_patient_per_session ON tickets (queue_date, session_type, patient_id) WHERE status IN ('waiting', 'called')`
- インデックス: `INDEX idx_tickets_queue_date_session_status_number (queue_date, session_type, status, ticket_number)`

---

## 4. ステータス遷移ルール

| ステータス | 意味 | 遷移先 |
| --- | --- | --- |
| `waiting` | 待機中 | `called`, `canceled` |
| `called` | 呼出中（診察案内中） | `done`, `no_show` |
| `done` | 診察完了（終端） | なし |
| `canceled` | キャンセル済（終端） | なし |
| `no_show` | 不在（終端） | なし |

- 許可されていない遷移は `409 Conflict` を返す。

---

## 5. API仕様

### 共通ルール
- リクエスト／レスポンスは `application/json`
- エラーレスポンス形式:

```json
{
  "error": {
    "code": "INVALID_STATUS_TRANSITION",
    "message": "チケットのステータス遷移が許可されていません: done から canceled へは遷移できません"
  }
}
```

### ヘルスチェック

#### `GET /health`
- `200 OK`: `{"status": "ok"}`

---

### 患者向けAPI

#### `GET /api/queue/status`
当日の待ち状況および受付状態を取得する。

- Query Params:
  - `session`（任意、`morning` / `afternoon`。省略時は現在 `open` 中の区分、なければ直近更新された区分）
- `200 OK`
```json
{
  "queue_date": "2026-12-08",
  "session": "morning",
  "reception_status": "open",
  "waiting_count": 5,
  "current_number": 12,
  "calling_numbers": [11, 12]
}
```
※呼び出し中がなければ `current_number` は `null`、`calling_numbers` は `[]`。当日まだどの区分も開始されていない場合は `session: null`, `reception_status: "closed"`。

#### `POST /api/tickets`
順番待ちを登録し、整理番号を発行する。

- Request:
```json
{
  "patient_id": "0000123456",
  "session": "morning"
}
```
※`session` は任意（省略時は現在 `open` 中の診療区分に自動割り当て）。
- バリデーション: `patient_id` は必須・`PatientIDValidator` に適合すること（標準：半角数字 1〜20桁）
- 受付終了時: 対象区分が `closed`（または受付中の区分なし）の場合は `409 Conflict`（`code: "RECEPTION_CLOSED"`）
- 二重受付防止: 同一受付日・同一診療区分に同じ `patient_id` で `waiting` または `called` のチケットがある場合は `409 Conflict`（`code: "DUPLICATE_ACTIVE_TICKET"`）
- `201 Created`
```json
{
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "queue_date": "2026-12-08",
  "session": "morning",
  "ticket_number": 18,
  "patient_id": "0000123456",
  "status": "waiting",
  "ahead_count": 5,
  "created_at": "2026-12-08T09:30:00+09:00",
  "updated_at": "2026-12-08T09:30:00+09:00"
}
```

#### `GET /api/tickets/:id`
指定したチケットの状態と、自分より前に待っている人数（`ahead_count`）を取得する。

- `ahead_count`: 同じ `queue_date` で `status = 'waiting'` かつ `ticket_number < 自分の番号` の件数（自分が `waiting` 以外のときは `0`）
- `200 OK` / `400 Bad Request`（不正なUUID） / `404 Not Found`

#### `POST /api/tickets/:id/cancel`
待機中のチケットをキャンセルする（`waiting` → `canceled`）。

- `200 OK`（更新後のチケット）
- `404 Not Found` / `409 Conflict`（`waiting` 以外の場合）

---

### 管理（受付スタッフ）向けAPI

すべての `/api/admin/*` エンドポイントには、Firebase Authentication の ID トークンおよび Custom Claim（`role: "admin"`）が必須。

- Header: `Authorization: Bearer <FIREBASE_ID_TOKEN>`
- 未指定・無効・期限切れトークン: `401 Unauthorized`（`code: "UNAUTHORIZED"`）
- `role: "admin"` を持たないユーザー: `403 Forbidden`（`code: "FORBIDDEN"`）

#### `GET /api/admin/sessions`
指定日の午前診・午後診の受付状態一覧を取得する。

- Query Params:
  - `date`（任意、`YYYY-MM-DD`。省略時は当日 `Asia/Tokyo`）
- `200 OK`
```json
{
  "queue_date": "2026-12-08",
  "sessions": [
    {
      "queue_date": "2026-12-08",
      "session": "morning",
      "status": "open",
      "opened_at": "2026-12-08T09:00:00+09:00",
      "closed_at": null,
      "updated_at": "2026-12-08T09:00:00+09:00"
    },
    {
      "queue_date": "2026-12-08",
      "session": "afternoon",
      "status": "closed",
      "opened_at": null,
      "closed_at": null,
      "updated_at": null
    }
  ]
}
```

#### `POST /api/admin/sessions/open`
当日の指定診療区分の受付を開始する。

- Request: `{"session": "morning"}`（`morning` / `afternoon`）
- `200 OK`（更新後の診療区分）
- `409 Conflict`: 既に受付中（`SESSION_ALREADY_OPEN`）または別区分が受付中（`ANOTHER_SESSION_ALREADY_OPEN`）

#### `POST /api/admin/sessions/close`
当日の指定診療区分の受付を終了する（新規受付のみ停止。既存チケットの呼び出し・キャンセル・完了更新は継続可能）。

- Request: `{"session": "morning"}`（`morning` / `afternoon`）
- `200 OK`（更新後の診療区分）
- `409 Conflict`: 既に受付終了済み（`SESSION_ALREADY_CLOSED`）

#### `GET /api/admin/tickets`
受付一覧を取得する。診療区分（午前→午後）・整理番号の昇順で返却。

- Query Params:
  - `date`（任意、`YYYY-MM-DD`。省略時は当日 `Asia/Tokyo`）
  - `session`（任意、`morning` / `afternoon`）
  - `status`（任意、`waiting` / `called` / `done` / `canceled` / `no_show`）
- `200 OK`
```json
{
  "queue_date": "2026-12-08",
  "session": "morning",
  "tickets": [ ... ]
}
```

#### `POST /api/admin/tickets/next`
当日の対象診療区分で最も番号の若い `waiting` チケットを1件取得し、`called` に更新する。
（同時実行対策として `SELECT ... FOR UPDATE SKIP LOCKED` を使用。受付終了後も呼び出し可能）

- Request（任意）: `{"session": "morning"}`（省略時は現在 `open` 中、なければ直近更新の診療区分を対象）
- `200 OK`（呼び出したチケット）
- `404 Not Found`（待機中の患者がいない場合: `code: "NO_WAITING_TICKETS"`）

#### `PATCH /api/admin/tickets/:id/status`
指定チケットのステータスを更新する（主に `called` → `done` / `no_show`）。

- Request:
```json
{
  "status": "done"
}
```
- `200 OK`（更新後のチケット）
- `400 Bad Request` / `404 Not Found` / `409 Conflict`

---

## 6. 実装ステップ

1. **環境構築**: `compose.yaml`（PostgreSQL 18）、マイグレーションSQL、設定読み込み（`internal/config`）
2. **ドメイン層（`internal/domain`）**: 値オブジェクト、`Ticket` 集約（状態遷移メソッド）、Repository インターフェース、ドメイン単体テスト
3. **アプリケーション層（`internal/application`）**: `TransactionManager` インターフェース、ユースケース実装、モックを使った単体テスト
4. **インフラ層（`internal/infrastructure`）**: `pgx/v5` による PostgreSQL リポジトリ（日別採番・`FOR UPDATE SKIP LOCKED`）、`TxManager`、`JSTClock`
5. **プレゼンテーション層（`internal/presentation`） & DI（`cmd/api/main.go`）**: Gin ルーター・ハンドラー、エラーマッピング、全コンポーネント接続
6. **動作確認**: Docker で PostgreSQL を起動して全APIの動作確認、`README.md` 更新
