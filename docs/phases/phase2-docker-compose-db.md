# Phase 2: Docker Compose + DB スキーマ

## 概要

PostgreSQL、Ory Kratos、Ory Hydra を Docker Compose で構成し、Broker DB のスキーマを psqldef で管理する開発環境を構築する。

---

## 2-1. Docker Compose サービス構成

### `docker-compose.yml`

```yaml
# NOTE: version キーは Docker Compose v2 で非推奨のため省略

services:
  # ── PostgreSQL ──────────────────────────────────────────
  postgres:
    image: postgres:16
    ports:
      - "5432:5432"
    environment:
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: postgres
    volumes:
      - postgres-data:/var/lib/postgresql/data
      - ./docker/postgres/init-databases.sh:/docker-entrypoint-initdb.d/01-init-databases.sh
      - ./db/schema.sql:/docker-entrypoint-initdb.d/schema.sql:ro
      - ./db/seed.sql:/docker-entrypoint-initdb.d/seed.sql:ro
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres"]
      interval: 5s
      timeout: 5s
      retries: 5

  # ── Kratos ──────────────────────────────────────────────
  kratos-migrate:
    image: oryd/kratos:v1.3.1
    depends_on:
      postgres:
        condition: service_healthy
    environment:
      DSN: postgres://kratos:kratos@postgres:5432/kratos_db?sslmode=disable
    command: migrate sql -e --yes
    restart: on-failure

  kratos:
    image: oryd/kratos:v1.3.1
    depends_on:
      kratos-migrate:
        condition: service_completed_successfully
    ports:
      - "4433:4433"  # Public API
      - "4434:4434"  # Admin API
    environment:
      DSN: postgres://kratos:kratos@postgres:5432/kratos_db?sslmode=disable
    volumes:
      - ./docker/kratos:/etc/config/kratos
    command: serve -c /etc/config/kratos/kratos.yml --dev --watch-courier

  # ── Hydra ───────────────────────────────────────────────
  hydra-migrate:
    image: oryd/hydra:v2.3.0
    depends_on:
      postgres:
        condition: service_healthy
    environment:
      DSN: postgres://hydra:hydra@postgres:5432/hydra_db?sslmode=disable
    command: migrate sql -e --yes
    restart: on-failure

  hydra:
    image: oryd/hydra:v2.3.0
    depends_on:
      hydra-migrate:
        condition: service_completed_successfully
    ports:
      - "4444:4444"  # Public API
      - "4445:4445"  # Admin API
    environment:
      DSN: postgres://hydra:hydra@postgres:5432/hydra_db?sslmode=disable
    command: serve all -c /etc/config/hydra/hydra.yml --dev
    volumes:
      - ./docker/hydra:/etc/config/hydra

volumes:
  postgres-data:
```

> **設計メモ**: Hydra の URLs 設定 (login, consent, logout) は `docker/hydra/hydra.yml` の `urls` セクションで一元管理する。docker-compose.yml の環境変数では DSN のみ設定し、設定ファイルとの二重定義を避ける。

### `docker/postgres/init-databases.sh`

PostgreSQL 初期化時に 3 つのデータベースとユーザーを作成し、Broker DB のスキーマ・シードデータを適用するスクリプト。

`/docker-entrypoint-initdb.d/` 内のスクリプトはファイル名のソート順で実行されるため、`01-` プレフィックスで最初に実行される。`schema.sql` と `seed.sql` は別途マウントし、このスクリプト内から `broker` ユーザーで `broker_db` に対して実行する。

```bash
#!/usr/bin/env bash
set -euo pipefail

# Kratos DB
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" <<-EOSQL
    CREATE USER kratos WITH PASSWORD 'kratos';
    CREATE DATABASE kratos_db OWNER kratos;
EOSQL

# Hydra DB
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" <<-EOSQL
    CREATE USER hydra WITH PASSWORD 'hydra';
    CREATE DATABASE hydra_db OWNER hydra;
EOSQL

# Broker DB
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" <<-EOSQL
    CREATE USER broker WITH PASSWORD 'broker';
    CREATE DATABASE broker_db OWNER broker;
EOSQL

# Broker DB schema + seed (broker ユーザーで broker_db に対して実行)
psql -v ON_ERROR_STOP=1 --username broker --dbname broker_db -f /docker-entrypoint-initdb.d/schema.sql
psql -v ON_ERROR_STOP=1 --username broker --dbname broker_db -f /docker-entrypoint-initdb.d/seed.sql
```

---

## 2-2. PostgreSQL スキーマ (`db/schema.sql`)

psqldef で管理する宣言的 DDL。差分ベースで適用される。

```sql
-- =============================================
-- ID Broker Schema
-- Managed by psqldef (declarative migration)
-- =============================================

-- tenants: テナント管理
CREATE TABLE tenants (
    tenant_id   VARCHAR(26) PRIMARY KEY,  -- ULID
    name        VARCHAR(255) NOT NULL,
    domain      VARCHAR(255) NOT NULL UNIQUE,
    auth_method VARCHAR(50) NOT NULL DEFAULT 'internal',
    idp_config  JSONB,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- users: ユーザー管理
CREATE TABLE users (
    user_id     VARCHAR(26) PRIMARY KEY,  -- ULID
    tenant_id   VARCHAR(26) NOT NULL REFERENCES tenants(tenant_id),
    email       VARCHAR(255) NOT NULL,
    status      VARCHAR(20) NOT NULL DEFAULT 'invited',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(tenant_id, email)
);

-- kratos_user_mapping: Kratos Identity との紐付け
CREATE TABLE kratos_user_mapping (
    user_id         VARCHAR(26) PRIMARY KEY REFERENCES users(user_id),
    kratos_user_id  VARCHAR(36) NOT NULL UNIQUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- external_idp_mapping: 外部 IdP との紐付け
CREATE TABLE external_idp_mapping (
    id              BIGSERIAL PRIMARY KEY,
    user_id         VARCHAR(26) NOT NULL REFERENCES users(user_id),
    provider        VARCHAR(100) NOT NULL,
    external_sub    VARCHAR(255) NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(provider, external_sub)
);

-- user_roles: ユーザーロール
CREATE TABLE user_roles (
    id          BIGSERIAL PRIMARY KEY,
    user_id     VARCHAR(26) NOT NULL REFERENCES users(user_id),
    role        VARCHAR(100) NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(user_id, role)
);
```

### テーブル関連図

```
tenants (1) ─── (N) users (1) ─── (1) kratos_user_mapping
                       │
                       ├── (N) external_idp_mapping
                       │
                       └── (N) user_roles
```

### インデックス方針

- `tenants.domain` → UNIQUE 制約でインデックス自動作成
- `users(tenant_id, email)` → UNIQUE 制約でインデックス自動作成
- `kratos_user_mapping.kratos_user_id` → UNIQUE 制約でインデックス自動作成
- `external_idp_mapping(provider, external_sub)` → UNIQUE 制約でインデックス自動作成
- `user_roles(user_id, role)` → UNIQUE 制約でインデックス自動作成

追加インデックスは Phase 8 のパフォーマンステスト結果に応じて検討。

---

## 2-3. Kratos 設定

### `docker/kratos/kratos.yml`

```yaml
version: v1.3.1

dsn: postgres://kratos:kratos@postgres:5432/kratos_db?sslmode=disable

serve:
  public:
    base_url: http://localhost:4433/
    cors:
      enabled: true
  admin:
    base_url: http://localhost:4434/

selfservice:
  default_browser_return_url: http://localhost:3000/
  allowed_return_urls:
    - http://localhost:3000

  methods:
    password:
      enabled: true
    link:
      enabled: false
    code:
      enabled: false

  flows:
    login:
      ui_url: http://localhost:3000/login
      lifespan: 10m
    registration:
      enabled: false  # Broker 経由で招待のみ
    verification:
      enabled: false
    recovery:
      enabled: false

identity:
  default_schema_id: default
  schemas:
    - id: default
      url: file:///etc/config/kratos/identity.schema.json

courier:
  smtp:
    connection_uri: smtps://test:test@mailslurper:1025/?skip_ssl_verify=true
```

### `docker/kratos/identity.schema.json`

```json
{
  "$id": "https://schemas.ory.sh/presets/kratos/quickstart/email-password/identity.schema.json",
  "$schema": "http://json-schema.org/draft-07/schema#",
  "title": "ID Broker Identity",
  "type": "object",
  "properties": {
    "traits": {
      "type": "object",
      "properties": {
        "email": {
          "type": "string",
          "format": "email",
          "title": "Email",
          "ory.sh/kratos": {
            "credentials": {
              "password": {
                "identifier": true
              }
            },
            "verification": {
              "via": "email"
            }
          }
        },
        "tenant_id": {
          "type": "string",
          "title": "Tenant ID"
        },
        "user_id": {
          "type": "string",
          "title": "User ID"
        }
      },
      "required": ["email"],
      "additionalProperties": false
    }
  }
}
```

---

## 2-4. Hydra 設定

### `docker/hydra/hydra.yml`

```yaml
version: v2.3.0

dsn: postgres://hydra:hydra@postgres:5432/hydra_db?sslmode=disable

serve:
  public:
    cors:
      enabled: true
      allowed_origins:
        - http://localhost:3000
      allowed_methods:
        - GET
        - POST
        - PUT
        - PATCH
        - DELETE
      allowed_headers:
        - Authorization
        - Content-Type
  admin:
    host: 0.0.0.0
    port: 4445

urls:
  self:
    issuer: http://localhost:4444
  login: http://localhost:8080/login
  consent: http://localhost:8080/consent
  logout: http://localhost:3000/logout

strategies:
  access_token: opaque

ttl:
  access_token: 1h
  refresh_token: 720h
  id_token: 1h
  auth_code: 10m

oauth2:
  expose_internal_errors: true
```

---

## 2-5. 初期データ投入スクリプト (開発用)

### `db/seed.sql`

開発・検証用のテナントデータ。PostgreSQL コンテナ初回起動時に `init-databases.sh` から自動投入される。

```sql
-- 開発用テナント (ULID は Crockford Base32 の 26 文字)
INSERT INTO tenants (tenant_id, name, domain, auth_method)
VALUES
    ('01JMQA0000DEVTENANT00001', 'Internal Corp', 'internal.example.com', 'internal'),
    ('01JMQA0000DEVTENANT00002', 'External Corp', 'external.example.com', 'external')
ON CONFLICT (tenant_id) DO NOTHING;
```

---

## 2-6. 初期化の仕組み

PostgreSQL 公式 Docker イメージは、データディレクトリが空の初回起動時に `/docker-entrypoint-initdb.d/` 内のファイルをファイル名のソート順で自動実行する (`.sh`, `.sql`, `.sql.gz` に対応)。

この仕組みを利用して、`docker compose up -d` だけで以下が自動完了する:

1. `01-init-databases.sh`: DB・ユーザー作成 → スキーマ・シード適用
2. Kratos/Hydra マイグレーション (各 migrate コンテナ)

> **注意**: 初期化スクリプトはデータディレクトリが空の場合のみ実行される。スキーマ変更後は `make migrate` (psqldef) で差分適用する。データを完全リセットするには `docker compose down -v` でボリュームを削除してから `docker compose up -d` を実行する。

---

## 完了条件

- [ ] `docker compose up -d` で postgres, kratos, hydra が全て healthy/running 状態になる
- [ ] `docker compose logs kratos` でマイグレーション成功ログが出力される
- [ ] `docker compose logs hydra` でマイグレーション成功ログが出力される
- [ ] 初回起動時に Broker DB のスキーマ・シードデータが自動適用される
- [ ] `make migrate` / `make migrate-dry-run` でスキーマ差分を管理できる
- [ ] 各テーブルの存在と外部キー制約を確認できる

### 検証コマンド例

```bash
# Docker Compose 起動 (初回はスキーマ・シード自動適用)
docker compose up -d

# 全サービスの状態確認
docker compose ps

# テーブル一覧確認
docker compose exec postgres psql -U broker -d broker_db -c "\dt"

# シードデータ確認
docker compose exec postgres psql -U broker -d broker_db -c "SELECT * FROM tenants;"

# スキーマ変更時の差分確認・適用
make migrate-dry-run
make migrate

# Kratos ヘルスチェック
curl http://localhost:4434/admin/identities

# Hydra ヘルスチェック
curl http://localhost:4445/health/alive

# 完全リセット
docker compose down -v && docker compose up -d
```
