# ID Broker 実装計画

## Context

認証基盤の中核コンポーネント「ID Broker」を Go で新規実装する。ID Broker はテナント判定・認証方式振り分け・ID紐付け管理を担い、Ory Kratos（パスワード認証）・Ory Hydra（OAuth2トークン発行）・External IdP（外部認証）を統合する。

**スコープ**: ID Broker (Go API) + Broker DB (PostgreSQL) + Docker Compose 開発環境
**スコープ外**: Client UI (React SPA)、Resource Server

---

## プロジェクト構成

```
id-broker-sample/
├── api/
│   └── typespec/
│       ├── package.json          # TypeSpec CLI + emitter 依存
│       ├── tspconfig.yaml        # OpenAPI 3.0 emitter 設定
│       ├── main.tsp              # API ルート定義
│       └── models/
│           ├── auth.tsp          # 認証関連モデル
│           └── admin.tsp         # 管理API関連モデル
├── gen/
│   └── api/
│       └── openapi.yaml          # TypeSpec から生成された OpenAPI
├── cmd/
│   └── broker/
│       └── main.go               # エントリポイント
├── id-broker/
│   ├── database/
│   │   ├── database.go           # gorm.Open ラッパー
│   │   ├── model/
│   │   │   └── *.gen.go          # GORM 生成モデル (gentool)
│   │   ├── repository/
│   │   │   ├── errors.go         # ErrNotFound センチネルエラー
│   │   │   ├── tenant_repo.go
│   │   │   ├── user_repo.go
│   │   │   ├── kratos_mapping_repo.go
│   │   │   ├── external_idp_mapping_repo.go
│   │   │   └── user_role_repo.go
│   │   └── uow/
│   │       └── uow.go            # UnitOfWork + RepositoryManager
│   ├── domain/
│   │   └── model/
│   │       ├── user.go           # User エンティティ (集約ルート)
│   │       ├── tenant.go         # Tenant エンティティ
│   │       ├── kratos_user_mapping.go
│   │       ├── user_role.go
│   │       └── external_idp_mapping.go
│   ├── handler/
│   │   ├── handler.go            # ogen Handler インターフェース実装
│   │   └── generated/            # ogen 生成コード (DO NOT EDIT)
│   ├── service/
│   │   ├── user_service.go       # ユーザー招待・ステータス管理
│   │   ├── auth_service.go       # ログインフロー制御 (Phase 5)
│   │   └── consent_service.go    # Consent 処理 (Phase 6)
│   ├── kratos/
│   │   └── client.go             # Ory Kratos API クライアント
│   ├── hydra/
│   │   └── client.go             # Ory Hydra Admin API クライアント (Phase 5)
│   └── spec/
│       └── openapi.yaml          # API spec
├── db/
│   └── schema.sql                # psqldef 用 DDL (全テーブル定義)
├── docker/
│   ├── kratos/
│   │   ├── kratos.yml            # Kratos 設定
│   │   └── identity.schema.json  # Identity スキーマ
│   └── hydra/
│       └── hydra.yml             # Hydra 設定
├── docker-compose.yml
├── Makefile
├── go.mod
├── go.sum
└── README.md
```

---

## Phase 1: プロジェクト基盤構築

### 1-1. Go モジュール初期化
- `go mod init github.com/tanan/id-broker-sample`
- 主要依存: `github.com/ogen-go/ogen`, `github.com/jackc/pgx/v5`, `github.com/oklog/ulid/v2`

### 1-2. TypeSpec セットアップ
- `id-broker/spec/package.json` に `@typespec/compiler`, `@typespec/http`, `@typespec/rest`, `@typespec/openapi3` を定義
- `id-broker/spec/tspconfig.yaml` で OpenAPI 3.0 出力先を同ディレクトリに設定
- `id-broker/spec/main.tsp` で全エンドポイントとモデルを定義

### 1-3. API エンドポイント定義 (TypeSpec)

| メソッド | パス | 説明 |
|---------|------|------|
| POST | `/login` | email + login_challenge → 認証方式判定 |
| POST | `/password-login` | email + password + login_challenge → Kratos 検証 |
| GET | `/callback` | External IdP コールバック |
| POST | `/consent` | Hydra consent 処理 |
| POST | `/admin/invite` | ユーザー招待 |
| GET | `/health` | ヘルスチェック |

### 1-4. ogen コード生成設定
- `id-broker/handler/gen/generate.go` に `//go:generate ogen --config .ogen.server.yml` 配置
- OpenAPI spec → Handler インターフェース + Router + リクエスト/レスポンス型を自動生成

### 1-5. Makefile
- `generate-openapi`: TypeSpec → OpenAPI 生成
- `generate-go`: ogen コード生成
- `build` / `run` / `lint` / `fmt` / `test` ターゲット
- `migrate` / `migrate-dry-run`: psqldef 実行

---

## Phase 2: Docker Compose + DB スキーマ

### 2-1. Docker Compose サービス構成

| サービス | イメージ | ポート |
|---------|---------|--------|
| postgres | postgres:16 | 5432 |
| kratos-migrate | oryd/kratos (migrate) | - |
| kratos | oryd/kratos | 4433, 4434 |
| hydra-migrate | oryd/hydra (migrate) | - |
| hydra | oryd/hydra | 4444, 4445 |

- PostgreSQL は Kratos DB, Hydra DB, Broker DB の3データベースを初期化スクリプトで作成
- ID Broker 本体はローカル実行 (`go run`) を想定

### 2-2. PostgreSQL スキーマ (`db/schema.sql`)

```sql
-- tenants
CREATE TABLE tenants (
    tenant_id   VARCHAR(26) PRIMARY KEY,  -- ULID
    name        VARCHAR(255) NOT NULL,
    domain      VARCHAR(255) NOT NULL UNIQUE,
    auth_method VARCHAR(50) NOT NULL DEFAULT 'internal',
    idp_config  JSONB,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- users
CREATE TABLE users (
    user_id     VARCHAR(26) PRIMARY KEY,  -- ULID
    tenant_id   VARCHAR(26) NOT NULL REFERENCES tenants(tenant_id),
    email       VARCHAR(255) NOT NULL,
    status      VARCHAR(20) NOT NULL DEFAULT 'invited',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(tenant_id, email)
);

-- kratos_user_mapping
CREATE TABLE kratos_user_mapping (
    user_id         VARCHAR(26) PRIMARY KEY REFERENCES users(user_id),
    kratos_user_id  VARCHAR(36) NOT NULL UNIQUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- external_idp_mapping
CREATE TABLE external_idp_mapping (
    id              BIGSERIAL PRIMARY KEY,
    user_id         VARCHAR(26) NOT NULL REFERENCES users(user_id),
    provider        VARCHAR(100) NOT NULL,
    external_sub    VARCHAR(255) NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(provider, external_sub)
);

-- user_roles
CREATE TABLE user_roles (
    id          BIGSERIAL PRIMARY KEY,
    user_id     VARCHAR(26) NOT NULL REFERENCES users(user_id),
    role        VARCHAR(100) NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(user_id, role)
);
```

### 2-3. Kratos 設定
- `docker/kratos/kratos.yml`: DSN, API flow 有効化, selfservice 設定
- `docker/kratos/identity.schema.json`: traits に `email`, `tenant_id`, `user_id` を定義

### 2-4. Hydra 設定
- `docker/hydra/hydra.yml`: DSN, URLs 設定, login/consent URL を Broker に向ける

---

## Phase 3: Repository 層

GORM を使った Repository 層 + UnitOfWork パターン。

- `tenant_repo.go`: `FindByEmailDomain(domain) → *domainmodel.Tenant`
- `user_repo.go`: `Create`, `FindByID`, `FindByEmailAndTenant`, `UpdateStatus`
- `kratos_mapping_repo.go`: `Create`, `FindByKratosUserID`
- `external_idp_mapping_repo.go`: `Create`, `FindByProviderAndSub`
- `user_role_repo.go`: `Create`, `FindByUserID`

全リポジトリはインターフェースを定義し、公開 API は `domain/model` を使用。
GORM モデル (`database/model`) は Repository 内部に隠蔽。
`database/uow/uow.go` で UnitOfWork + RepositoryManager を提供。

---

## Phase 4: Admin 招待 API (`POST /admin/invite`)

### フロー
1. リクエスト受信 (email, role)
2. email ドメインから tenant_id を解決
3. ULID で user_id を生成
4. Kratos Admin API で Identity 作成 → kratos_user_id 取得
5. DB トランザクション内で:
   - `users` レコード作成 (status=invited)
   - `kratos_user_mapping` 作成
   - `user_roles` 作成

### 実装ファイル
- `id-broker/handler/handler.go` → `AdminInviteUser()` メソッド
- `id-broker/service/user_service.go` → `InviteUser()` ビジネスロジック
- `id-broker/kratos/client.go` → `CreateIdentity()` Kratos API 呼び出し

---

## Phase 5: 内部ログインフロー (`POST /login` + `POST /password-login`)

### POST /login フロー
1. email + login_challenge を受信
2. email ドメインから tenant 判定
3. DB から user 情報取得 (user_id, status, auth_method)
4. auth_method に応じてレスポンス返却:
   - `internal` → パスワード入力画面への遷移指示
   - `external` → External IdP へのリダイレクト URL

### POST /password-login フロー
1. email + password + login_challenge を受信
2. Kratos API Flow でパスワード検証 → kratos_user_id 取得
3. DB で kratos_user_id → user_id 解決
4. status が `invited` なら `active` に更新
5. Hydra `accept_login_request(subject=user_id)` → リダイレクト URL 返却

### 実装ファイル
- `id-broker/service/auth_service.go` → `DetermineAuthMethod()`, `PasswordLogin()`
- `id-broker/hydra/client.go` → `GetLoginRequest()`, `AcceptLoginRequest()`

---

## Phase 6: Consent フロー (`POST /consent`)

### フロー
1. consent_challenge を受信
2. Hydra から consent request 情報取得
3. user_id から tenant_id, roles を DB から取得
4. Hydra `accept_consent_request` にカスタムクレーム (tenant_id, roles) を含めて送信

### 実装ファイル
- `id-broker/service/consent_service.go` → `HandleConsent()`
- `id-broker/hydra/client.go` → `GetConsentRequest()`, `AcceptConsentRequest()`

---

## Phase 7: External IdP フロー (`GET /callback`)

### フロー
1. External IdP からのコールバック受信 (code + state)
2. state から login_challenge を復元
3. IdP にトークン交換 → id_token から external_sub, email 抽出
4. DB で `external_idp_mapping` を検索
5. 未登録の場合: invited ユーザーを検索し、マッピング作成 + active 更新
6. Hydra `accept_login_request(subject=user_id)` → リダイレクト

### 実装ファイル
- `id-broker/service/auth_service.go` → `HandleExternalCallback()`
- `id-broker/handler/handler.go` → `CallbackHandleCallback()` メソッド

---

## Phase 8: テスト・品質

### ユニットテスト
- `go.uber.org/mock` でリポジトリ/クライアントのモック生成
- Service 層の各メソッドをテスト

### インテグレーションテスト
- `testcontainers-go` で PostgreSQL コンテナを起動
- Repository 層の CRUD をテスト

### E2E テスト
- Docker Compose 上で招待 → ログイン → トークン取得の全フローをテスト

---

## 実装順序と依存関係

```
Phase 1 (基盤) → Phase 2 (Docker+DB) → Phase 3 (Repository)
                                              ↓
                                        Phase 4 (Admin招待)
                                              ↓
                                        Phase 5 (内部ログイン)
                                              ↓
                                        Phase 6 (Consent)
                                              ↓
                                        Phase 7 (External IdP)
                                              ↓
                                        Phase 8 (テスト)
```

---

## 検証方法

1. **Phase 2 完了時**: `docker compose up` で全サービス起動確認。`psqldef --dry-run` でスキーマ適用確認
2. **Phase 4 完了時**: `curl POST /admin/invite` で招待 → DB にレコード確認 → Kratos Admin API で Identity 確認
3. **Phase 5 完了時**: `curl POST /login` → `curl POST /password-login` → Hydra リダイレクト URL 取得確認
4. **Phase 6 完了時**: consent フロー通過 → access_token 内の sub=user_id とカスタムクレーム確認
5. **Phase 8 完了時**: `make test` で全テスト pass、`make lint` でエラーなし

---

## 主要な設計判断

| 判断 | 理由 |
|------|------|
| ULID (UUID ではなく) | 時刻ソート可能、生成に協調不要 |
| GORM (gentool で生成) | 型安全なモデル生成、マイグレーション親和性 |
| ogen (手書きルーティングではなく) | 型安全、コンパイル時検証、リフレクション不要 |
| TypeSpec (手書き OpenAPI ではなく) | 簡潔な DSL、エラーが起きにくい |
| psqldef (マイグレーションファイルではなく) | 宣言的スキーマ、差分ベース、順序管理不要 |
| リポジトリインターフェース | モックによるユニットテスト可能 |
| handler/service/repo 3層構造 | 関心の分離、各層を独立テスト可能 |
