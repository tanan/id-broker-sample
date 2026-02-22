# Phase 1: プロジェクト基盤構築

## 概要

Go モジュール、TypeSpec による API 定義、ogen によるコード生成、Makefile を構築し、開発の土台を作る。

---

## 1-1. Go モジュール初期化

### コマンド

```bash
go mod init github.com/tanan/id-broker-sample
```

### 主要依存パッケージ

| パッケージ | 用途 |
|-----------|------|
| `github.com/ogen-go/ogen` | OpenAPI → Go コード生成 |
| `github.com/jackc/pgx/v5` | PostgreSQL ドライバ (connection pool 含む) |
| `github.com/oklog/ulid/v2` | ULID 生成 |
| `go.uber.org/mock` | モック生成 (テスト用) |
| `go.uber.org/zap` | 構造化ロギング |

---

## 1-2. TypeSpec セットアップ

### ディレクトリ構成

```
id-broker/spec/
├── package.json
├── tspconfig.yaml
├── main.tsp
├── openapi.yaml          ← 生成される OpenAPI spec
└── models/
    ├── auth.tsp
    └── admin.tsp
```

### `id-broker/spec/package.json`

```json
{
  "name": "id-broker-api",
  "private": true,
  "dependencies": {
    "@typespec/compiler": "^1.0.0",
    "@typespec/http": "^1.0.0",
    "@typespec/rest": "^0.79.0",
    "@typespec/openapi3": "^1.0.0",
    "@typespec/openapi": "^1.0.0"
  },
  "scripts": {
    "build": "tsp compile .",
    "watch": "tsp compile . --watch",
    "format": "tsp format **/*.tsp"
  }
}
```

### `id-broker/spec/tspconfig.yaml`

```yaml
emit:
  - "@typespec/openapi3"
options:
  "@typespec/openapi3":
    emitter-output-dir: "{project-root}"
    file-type: yaml
```

### `id-broker/spec/main.tsp`

```typespec
import "@typespec/http";
import "@typespec/rest";
import "@typespec/openapi";
import "@typespec/openapi3";

import "./models/auth.tsp";
import "./models/admin.tsp";

using Http;
using Rest;
using OpenAPI;

@service(#{
  title: "ID Broker API",
})
@server("http://localhost:8080", "Local development server")
namespace IdBroker;

// ── Health Check ─────────────────────────────────────────

@route("/health")
@tag("Health")
interface Health {
  @get
  check(): HealthResponse;
}

// ── Authentication ───────────────────────────────────────

@route("/login")
@tag("Auth")
interface Login {
  /** email + login_challenge から認証方式を判定 */
  @post
  determineAuthMethod(@body body: LoginRequest): LoginResponse | ErrorResponse;
}

@route("/password-login")
@tag("Auth")
interface PasswordLogin {
  /** Kratos によるパスワード認証 */
  @post
  passwordLogin(@body body: PasswordLoginRequest): PasswordLoginResponse | ErrorResponse;
}

@route("/callback")
@tag("Auth")
interface Callback {
  /** External IdP コールバック */
  @get
  handleCallback(
    @query code: string,
    @query state: string,
  ): CallbackResponse | ErrorResponse;
}

// ── Consent ──────────────────────────────────────────────

@route("/consent")
@tag("Consent")
interface Consent {
  /** Hydra consent 処理 */
  @post
  handleConsent(@body body: ConsentRequest): ConsentResponse | ErrorResponse;
}

// ── Admin ────────────────────────────────────────────────

@route("/admin")
@tag("Admin")
interface Admin {
  /** ユーザー招待 */
  @route("/invite")
  @post
  inviteUser(@body body: InviteUserRequest): InviteUserResponse | ErrorResponse;
}
```

### `id-broker/spec/models/auth.tsp`

```typespec
using Http;

namespace IdBroker;

// ── Common ───────────────────────────────────────────────

model ErrorResponse {
  @statusCode statusCode: 400 | 401 | 404 | 500;
  error: string;
  message: string;
}

model HealthResponse {
  @statusCode statusCode: 200;
  status: "ok";
}

// ── Login ────────────────────────────────────────────────

model LoginRequest {
  email: string;
  login_challenge: string;
}

/** 認証方式の判定 */
enum AuthMethod {
  internal,
  external,
}

model LoginResponse {
  @statusCode statusCode: 200;
  auth_method: AuthMethod;

  /** internal の場合は null、external の場合はリダイレクト URL */
  redirect_url?: string;

  /** internal の場合にフロント側で利用 */
  login_challenge?: string;
}

// ── Password Login ───────────────────────────────────────

model PasswordLoginRequest {
  email: string;
  password: string;
  login_challenge: string;
}

model PasswordLoginResponse {
  @statusCode statusCode: 200;

  /** Hydra の redirect URL */
  redirect_url: string;
}

// ── Callback ─────────────────────────────────────────────

model CallbackResponse {
  @statusCode statusCode: 302;
  @header("Location") location: string;
}

// ── Consent ──────────────────────────────────────────────

model ConsentRequest {
  consent_challenge: string;
}

model ConsentResponse {
  @statusCode statusCode: 200;

  /** Hydra の redirect URL */
  redirect_url: string;
}
```

### `id-broker/spec/models/admin.tsp`

```typespec
using Http;

namespace IdBroker;

// ── Invite ───────────────────────────────────────────────

model InviteUserRequest {
  email: string;
  role: string;
}

model InviteUserResponse {
  @statusCode statusCode: 201;
  user_id: string;
  email: string;
  tenant_id: string;
  status: "invited";
}
```

---

## 1-3. ogen コード生成設定

### `.ogen.server.yml`

```yaml
---
# sets generator options.
generator:
  # sets generator features.
  features:
    enable:
      # Enables paths server generation
      - "paths/server"
      # Enables validation of server responses
      - "server/response/validation"
      # Enables OpenTelemetry integration
      - "ogen/otel"
    disable_all: true
```

`disable_all: true` により、クライアントコード等の不要なコードを生成せず、サーバーに必要なコードのみを生成する。

### `id-broker/handler/gen/generate.go`

```go
package gen

//go:generate go run github.com/ogen-go/ogen/cmd/ogen@latest --target . --clean --config ../../../.ogen.server.yml ../../../id-broker/spec/openapi.yaml
```

生成されるファイル群 (`id-broker/handler/gen/`):
- `oas_server_gen.go` - Handler インターフェース定義 + HTTP サーバー
- `oas_handlers_gen.go` - リクエストハンドラ
- `oas_schemas_gen.go` - リクエスト/レスポンス型
- `oas_parameters_gen.go` - パスパラメータ/クエリパラメータ型
- `oas_router_gen.go` - ルーティングテーブル

---

## 1-4. エントリポイント (`cmd/broker/main.go`) の雛形

```go
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// TODO: Phase 2 以降で DB 接続、Kratos/Hydra クライアント初期化
	// TODO: Phase 3 以降で Repository 初期化
	// TODO: Handler 実装後に ogen サーバー構築

	port := envOrDefault("PORT", "8080")
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%s", port),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Starting ID Broker on :%s", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("Shutdown error: %v", err)
	}
}

func envOrDefault(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}
```

---

## 1-5. Makefile

```makefile
.PHONY: all generate generate-openapi generate-go build run test lint fmt migrate migrate-dry-run up down clean

# ── Code Generation ──────────────────────────────────────
generate: generate-openapi generate-go

generate-openapi:
	cd id-broker/spec && npm run build

generate-go:
	go generate ./id-broker/handler/gen/...

# ── Build ────────────────────────────────────────────────
build: generate
	CGO_ENABLED=0 go build -o bin/broker ./cmd/broker

run: build
	./bin/broker

# ── Docker ───────────────────────────────────────────────
up:
	docker compose up -d

down:
	docker compose down

# ── Database ─────────────────────────────────────────────
DB_USER ?= broker
DB_PASSWORD ?= broker
DB_HOST ?= localhost
DB_PORT ?= 5432
DB_NAME ?= broker_db

migrate:
	psqldef -U $(DB_USER) -W $(DB_PASSWORD) -h $(DB_HOST) -p $(DB_PORT) $(DB_NAME) < db/schema.sql

migrate-dry-run:
	psqldef -U $(DB_USER) -W $(DB_PASSWORD) -h $(DB_HOST) -p $(DB_PORT) $(DB_NAME) --dry-run < db/schema.sql

# ── Quality ──────────────────────────────────────────────
test:
	go test -v -race ./id-broker/...

lint:
	golangci-lint run ./...

fmt:
	go fmt ./...

# ── Clean ────────────────────────────────────────────────
clean:
	rm -rf bin/
```

---

## 1-6. `.gitignore`

```gitignore
# Go
bin/
*.exe
*.test
*.out

# Node (TypeSpec)
id-broker/spec/node_modules/
id-broker/spec/tsp-output/

# Generated (tracked selectively)
# id-broker/spec/openapi.yaml は Git 管理する
# id-broker/handler/gen/ の生成コードも Git 管理する

# IDE
.idea/
.vscode/
*.swp

# OS
.DS_Store
```

---

## 完了条件

- [ ] `go mod tidy` がエラーなく完了
- [ ] `cd id-broker/spec && npm install && npm run build` で `id-broker/spec/openapi.yaml` が生成される
- [ ] `go generate ./id-broker/handler/gen/...` で ogen コードが生成される
- [ ] `go build ./cmd/broker` がコンパイル成功
- [ ] `make generate && make build` が通る
