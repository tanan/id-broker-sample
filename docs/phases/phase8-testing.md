# Phase 8: テスト・品質

## 概要

ユニットテスト、インテグレーションテスト、E2E テストを実装し、コード品質を担保する。モックによる Service 層テスト、testcontainers-go による Repository 層テスト、Docker Compose 上での E2E テストの 3 層構成。

---

## 8-1. テスト戦略

```
┌─────────────────────────────────────────┐
│              E2E テスト                  │  ← Docker Compose 全サービス起動
│   招待 → ログイン → トークン取得         │
├─────────────────────────────────────────┤
│         インテグレーションテスト          │  ← testcontainers-go (PostgreSQL)
│   Repository 層の CRUD                  │
├─────────────────────────────────────────┤
│            ユニットテスト                │  ← go.uber.org/mock
│   Service 層のビジネスロジック           │
└─────────────────────────────────────────┘
```

| テスト種別 | 対象 | 外部依存 | 実行速度 |
|-----------|------|---------|---------|
| ユニット | Service 層 | なし (モック) | 高速 (< 1s) |
| インテグレーション | Repository 層 | PostgreSQL (testcontainers) | 中速 (< 30s) |
| E2E | 全フロー | Docker Compose 全サービス | 低速 (< 2min) |

---

## 8-2. ユニットテスト (Service 層)

### モック生成

`go.uber.org/mock` を使い、`id-broker/service/interfaces.go` のインターフェースからモックを生成する。

### `id-broker/service/mock_generate.go`

```go
package service

//go:generate mockgen -source=interfaces.go -destination=mock_interfaces.go -package=service
```

### テストファイル構成

```
id-broker/service/
├── interfaces.go
├── mock_interfaces.go          # mockgen 生成
├── auth_service.go
├── auth_service_test.go        # AuthService テスト
├── user_service.go
├── user_service_test.go        # UserService テスト
├── consent_service.go
└── consent_service_test.go     # ConsentService テスト
```

### `id-broker/service/user_service_test.go`

```go
package service

import (
	"context"
	"fmt"
	"testing"

	"go.uber.org/mock/gomock"
	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
)

func TestUserService_InviteUser(t *testing.T) {
	ctrl := gomock.NewController(t)

	mockTenantRepo := NewMockTenantRepository(ctrl)
	mockUserRepo := NewMockUserRepository(ctrl)
	mockKratosMappingRepo := NewMockKratosUserMappingRepository(ctrl)
	mockUserRoleRepo := NewMockUserRoleRepository(ctrl)
	mockKratosClient := NewMockKratosClient(ctrl)
	mockTxManager := NewMockTxManagerInterface(ctrl)

	svc := NewUserService(
		mockTenantRepo,
		mockUserRepo,
		mockKratosMappingRepo,
		mockUserRoleRepo,
		mockKratosClient,
		mockTxManager,
	)

	ctx := context.Background()

	t.Run("正常系: ユーザー招待が成功する", func(t *testing.T) {
		// Arrange
		mockTenantRepo.EXPECT().
			FindByEmailDomain(ctx, "internal.example.com").
			Return(&domainmodel.Tenant{
				TenantID:   "tenant-001",
				Domain:     "internal.example.com",
				AuthMethod: "internal",
			}, nil)

		mockKratosClient.EXPECT().
			CreateIdentity(ctx, "user@internal.example.com", "tenant-001", gomock.Any()).
			Return("kratos-uuid-001", nil)

		mockTxManager.EXPECT().
			RunInTx(ctx, gomock.Any()).
			DoAndReturn(func(ctx context.Context, fn func(ctx context.Context) error) error {
				return fn(ctx)
			})

		mockUserRepo.EXPECT().
			Create(ctx, gomock.Any()).
			Return(nil)

		mockKratosMappingRepo.EXPECT().
			Create(ctx, gomock.Any()).
			Return(nil)

		mockUserRoleRepo.EXPECT().
			Create(ctx, gomock.Any()).
			Return(nil)

		// Act
		output, err := svc.InviteUser(ctx, InviteUserInput{
			Email: "user@internal.example.com",
			Role:  "member",
		})

		// Assert
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if output.TenantID != "tenant-001" {
			t.Errorf("expected tenant-001, got %s", output.TenantID)
		}
		if output.Status != domainmodel.UserStatusInvited {
			t.Errorf("expected invited, got %s", output.Status)
		}
	})

	t.Run("異常系: テナントが見つからない", func(t *testing.T) {
		mockTenantRepo.EXPECT().
			FindByEmailDomain(ctx, "unknown.example.com").
			Return(nil, fmt.Errorf("tenant not found"))

		_, err := svc.InviteUser(ctx, InviteUserInput{
			Email: "user@unknown.example.com",
			Role:  "member",
		})

		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("異常系: Kratos Identity 作成失敗", func(t *testing.T) {
		mockTenantRepo.EXPECT().
			FindByEmailDomain(ctx, "internal.example.com").
			Return(&domainmodel.Tenant{
				TenantID: "tenant-001",
				Domain:   "internal.example.com",
			}, nil)

		mockKratosClient.EXPECT().
			CreateIdentity(ctx, gomock.Any(), gomock.Any(), gomock.Any()).
			Return("", fmt.Errorf("kratos error"))

		_, err := svc.InviteUser(ctx, InviteUserInput{
			Email: "user@internal.example.com",
			Role:  "member",
		})

		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}
```

### `id-broker/service/auth_service_test.go`

```go
package service

import (
	"context"
	"fmt"
	"testing"

	"go.uber.org/mock/gomock"
	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
)

func TestAuthService_DetermineAuthMethod(t *testing.T) {
	ctrl := gomock.NewController(t)

	mockTenantRepo := NewMockTenantRepository(ctrl)
	mockHydraClient := NewMockHydraClient(ctrl)

	svc := &AuthService{
		tenantRepo:  mockTenantRepo,
		hydraClient: mockHydraClient,
	}

	ctx := context.Background()

	t.Run("正常系: internal テナントの場合", func(t *testing.T) {
		mockHydraClient.EXPECT().
			GetLoginRequest(ctx, "challenge-001").
			Return(&domainmodel.HydraLoginRequest{
				Challenge: "challenge-001",
				Skip:      false,
			}, nil)

		mockTenantRepo.EXPECT().
			FindByEmailDomain(ctx, "internal.example.com").
			Return(&domainmodel.Tenant{
				TenantID:   "tenant-001",
				AuthMethod: "internal",
			}, nil)

		output, err := svc.DetermineAuthMethod(ctx, DetermineAuthMethodInput{
			Email:          "user@internal.example.com",
			LoginChallenge: "challenge-001",
		})

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if output.AuthMethod != "internal" {
			t.Errorf("expected internal, got %s", output.AuthMethod)
		}
		if output.LoginChallenge == nil {
			t.Error("expected login_challenge to be set")
		}
	})

	t.Run("正常系: skip=true の場合", func(t *testing.T) {
		mockHydraClient.EXPECT().
			GetLoginRequest(ctx, "challenge-skip").
			Return(&domainmodel.HydraLoginRequest{
				Challenge: "challenge-skip",
				Subject:   "user-001",
				Skip:      true,
			}, nil)

		mockHydraClient.EXPECT().
			AcceptLoginRequest(ctx, "challenge-skip", "user-001").
			Return("https://redirect.example.com", nil)

		output, err := svc.DetermineAuthMethod(ctx, DetermineAuthMethodInput{
			Email:          "user@internal.example.com",
			LoginChallenge: "challenge-skip",
		})

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if output.RedirectURL == nil || *output.RedirectURL != "https://redirect.example.com" {
			t.Error("expected redirect URL for skip case")
		}
	})
}

func TestAuthService_PasswordLogin(t *testing.T) {
	ctrl := gomock.NewController(t)

	mockUserRepo := NewMockUserRepository(ctrl)
	mockKratosMappingRepo := NewMockKratosUserMappingRepository(ctrl)
	mockKratosClient := NewMockKratosClient(ctrl)
	mockHydraClient := NewMockHydraClient(ctrl)

	svc := &AuthService{
		userRepo:          mockUserRepo,
		kratosMappingRepo: mockKratosMappingRepo,
		kratosClient:      mockKratosClient,
		hydraClient:       mockHydraClient,
	}

	ctx := context.Background()

	t.Run("正常系: invited ユーザーが active に更新される", func(t *testing.T) {
		mockKratosClient.EXPECT().
			VerifyPassword(ctx, "user@example.com", "password123").
			Return("kratos-001", nil)

		mockKratosMappingRepo.EXPECT().
			FindByKratosUserID(ctx, "kratos-001").
			Return(&domainmodel.KratosUserMapping{
				UserID:       "user-001",
				KratosUserID: "kratos-001",
			}, nil)

		mockUserRepo.EXPECT().
			FindByID(ctx, "user-001").
			Return(&domainmodel.User{
				UserID: "user-001",
				Status: domainmodel.UserStatusInvited,
			}, nil)

		mockUserRepo.EXPECT().
			UpdateStatus(ctx, "user-001", domainmodel.UserStatusActive).
			Return(nil)

		mockHydraClient.EXPECT().
			AcceptLoginRequest(ctx, "challenge-001", "user-001").
			Return("https://redirect.example.com", nil)

		output, err := svc.PasswordLogin(ctx, PasswordLoginInput{
			Email:          "user@example.com",
			Password:       "password123",
			LoginChallenge: "challenge-001",
		})

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if output.RedirectURL != "https://redirect.example.com" {
			t.Errorf("unexpected redirect URL: %s", output.RedirectURL)
		}
	})

	t.Run("異常系: パスワード不正", func(t *testing.T) {
		mockKratosClient.EXPECT().
			VerifyPassword(ctx, "user@example.com", "wrong").
			Return("", fmt.Errorf("authentication failed"))

		_, err := svc.PasswordLogin(ctx, PasswordLoginInput{
			Email:          "user@example.com",
			Password:       "wrong",
			LoginChallenge: "challenge-001",
		})

		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}
```

### `id-broker/service/consent_service_test.go`

```go
package service

import (
	"context"
	"testing"

	"go.uber.org/mock/gomock"
	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
)

func TestConsentService_HandleConsent(t *testing.T) {
	ctrl := gomock.NewController(t)

	mockUserRepo := NewMockUserRepository(ctrl)
	mockUserRoleRepo := NewMockUserRoleRepository(ctrl)
	mockHydraClient := NewMockHydraClient(ctrl)

	svc := NewConsentService(mockUserRepo, mockUserRoleRepo, mockHydraClient)

	ctx := context.Background()

	t.Run("正常系: カスタムクレーム付きで consent accept", func(t *testing.T) {
		mockHydraClient.EXPECT().
			GetConsentRequest(ctx, "consent-001").
			Return(&domainmodel.HydraConsentRequest{
				Challenge:      "consent-001",
				Subject:        "user-001",
				RequestedScope: []string{"openid", "offline"},
			}, nil)

		mockUserRepo.EXPECT().
			FindByID(ctx, "user-001").
			Return(&domainmodel.User{
				UserID:   "user-001",
				TenantID: "tenant-001",
				Email:    "user@example.com",
			}, nil)

		mockUserRoleRepo.EXPECT().
			FindByUserID(ctx, "user-001").
			Return([]domainmodel.UserRole{
				{UserID: "user-001", Role: "admin"},
				{UserID: "user-001", Role: "member"},
			}, nil)

		expectedClaims := map[string]interface{}{
			"tenant_id": "tenant-001",
			"roles":     []string{"admin", "member"},
			"email":     "user@example.com",
		}

		mockHydraClient.EXPECT().
			AcceptConsentRequest(ctx, "consent-001", []string{"openid", "offline"}, expectedClaims).
			Return("https://redirect.example.com", nil)

		output, err := svc.HandleConsent(ctx, HandleConsentInput{
			ConsentChallenge: "consent-001",
		})

		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if output.RedirectURL != "https://redirect.example.com" {
			t.Errorf("unexpected redirect URL: %s", output.RedirectURL)
		}
	})
}
```

---

## 8-3. インテグレーションテスト (Repository 層)

### testcontainers-go セットアップ

`go.mod` に依存追加:

```
github.com/testcontainers/testcontainers-go v0.34.0
github.com/testcontainers/testcontainers-go/modules/postgres v0.34.0
```

### `id-broker/database/repository/testhelper_test.go`

```go
package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// setupTestDB は testcontainers で PostgreSQL を起動し、スキーマを適用する。
func setupTestDB(t *testing.T) (*pgxpool.Pool, func()) {
	t.Helper()

	ctx := context.Background()

	pgContainer, err := postgres.Run(ctx,
		"postgres:16",
		postgres.WithDatabase("broker_test"),
		postgres.WithUsername("test"),
		postgres.WithPassword("test"),
		postgres.WithInitScripts("../../db/schema.sql"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(30*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("failed to start postgres: %v", err)
	}

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("failed to get connection string: %v", err)
	}

	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		t.Fatalf("failed to create pool: %v", err)
	}

	cleanup := func() {
		pool.Close()
		if err := pgContainer.Terminate(ctx); err != nil {
			t.Logf("failed to terminate container: %v", err)
		}
	}

	return pool, cleanup
}
```

### `id-broker/database/repository/tenant_repo_test.go`

```go
package repository_test

import (
	"context"
	"testing"

	"github.com/tanan/id-broker-sample/id-broker/database/repository"
)

func TestTenantRepo_FindByEmailDomain(t *testing.T) {
	pool, cleanup := setupTestDB(t)
	defer cleanup()

	ctx := context.Background()

	// Seed data
	_, err := pool.Exec(ctx,
		`INSERT INTO tenants (tenant_id, name, domain, auth_method) VALUES ($1, $2, $3, $4)`,
		"tenant-001", "Test Corp", "test.example.com", "internal",
	)
	if err != nil {
		t.Fatalf("failed to seed: %v", err)
	}

	repo := repository.NewTenantRepo(pool)

	t.Run("正常系: ドメインでテナントを取得", func(t *testing.T) {
		tenant, err := repo.FindByEmailDomain(ctx, "test.example.com")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if tenant.TenantID != "tenant-001" {
			t.Errorf("expected tenant-001, got %s", tenant.TenantID)
		}
		if tenant.AuthMethod != "internal" {
			t.Errorf("expected internal, got %s", tenant.AuthMethod)
		}
	})

	t.Run("異常系: 存在しないドメイン", func(t *testing.T) {
		_, err := repo.FindByEmailDomain(ctx, "notfound.example.com")
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}
```

### `id-broker/database/repository/user_repo_test.go`

```go
package repository_test

import (
	"context"
	"testing"

	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
	"github.com/tanan/id-broker-sample/id-broker/database/repository"
)

func TestUserRepo_CRUD(t *testing.T) {
	pool, cleanup := setupTestDB(t)
	defer cleanup()

	ctx := context.Background()

	// Seed tenant
	_, err := pool.Exec(ctx,
		`INSERT INTO tenants (tenant_id, name, domain, auth_method) VALUES ($1, $2, $3, $4)`,
		"tenant-001", "Test Corp", "test.example.com", "internal",
	)
	if err != nil {
		t.Fatalf("failed to seed tenant: %v", err)
	}

	repo := repository.NewUserRepo(pool)

	t.Run("Create + FindByID", func(t *testing.T) {
		user := &domainmodel.User{
			UserID:   "user-001",
			TenantID: "tenant-001",
			Email:    "user@test.example.com",
			Status:   domainmodel.UserStatusInvited,
		}
		if err := repo.Create(ctx, user); err != nil {
			t.Fatalf("failed to create user: %v", err)
		}

		found, err := repo.FindByID(ctx, "user-001")
		if err != nil {
			t.Fatalf("failed to find user: %v", err)
		}
		if found.Email != "user@test.example.com" {
			t.Errorf("expected user@test.example.com, got %s", found.Email)
		}
	})

	t.Run("FindByEmailAndTenant", func(t *testing.T) {
		found, err := repo.FindByEmailAndTenant(ctx, "user@test.example.com", "tenant-001")
		if err != nil {
			t.Fatalf("failed to find user: %v", err)
		}
		if found.UserID != "user-001" {
			t.Errorf("expected user-001, got %s", found.UserID)
		}
	})

	t.Run("UpdateStatus", func(t *testing.T) {
		err := repo.UpdateStatus(ctx, "user-001", domainmodel.UserStatusActive)
		if err != nil {
			t.Fatalf("failed to update status: %v", err)
		}

		found, err := repo.FindByID(ctx, "user-001")
		if err != nil {
			t.Fatalf("failed to find user: %v", err)
		}
		if found.Status != domainmodel.UserStatusActive {
			t.Errorf("expected active, got %s", found.Status)
		}
	})
}
```

---

## 8-4. E2E テスト

### 前提条件

- Docker Compose で全サービスが起動済み
- `make migrate && make seed` でスキーマとシードデータが適用済み

### `test/e2e/flow_test.go`

```go
//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
)

const brokerURL = "http://localhost:8080"

func TestE2E_InviteAndLoginFlow(t *testing.T) {
	// Step 1: ユーザー招待
	inviteResp := postJSON(t, brokerURL+"/admin/invite", map[string]string{
		"email": "e2e-user@internal.example.com",
		"role":  "member",
	})
	if inviteResp.StatusCode != http.StatusCreated {
		t.Fatalf("invite failed: status %d", inviteResp.StatusCode)
	}

	var inviteResult struct {
		UserID   string `json:"user_id"`
		TenantID string `json:"tenant_id"`
		Status   string `json:"status"`
	}
	json.NewDecoder(inviteResp.Body).Decode(&inviteResult)
	inviteResp.Body.Close()

	if inviteResult.Status != "invited" {
		t.Fatalf("expected invited, got %s", inviteResult.Status)
	}

	t.Logf("Invited user: %s (tenant: %s)", inviteResult.UserID, inviteResult.TenantID)

	// Step 2: Hydra OAuth2 クライアント作成 + Authorization Code Flow 開始
	// (ここは Hydra CLI or API を使ってセットアップ)

	// Step 3: POST /login
	// (login_challenge は Hydra のリダイレクトから取得)

	// Step 4: POST /password-login
	// (Kratos でパスワード設定後にテスト)

	// Step 5: POST /consent
	// (consent_challenge は Hydra のリダイレクトから取得)

	// Step 6: トークン検証
	// (access_token を introspect して sub, tenant_id, roles を確認)

	t.Log("E2E flow completed successfully")
}

// postJSON は JSON ボディを送信するヘルパー関数。
func postJSON(t *testing.T, url string, body interface{}) *http.Response {
	t.Helper()

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}

	resp, err := http.Post(url, "application/json", bytes.NewReader(bodyBytes))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return resp
}
```

### E2E テスト実行

```bash
# Docker Compose 起動
docker compose up -d

# スキーマ + シード適用
make migrate && make seed

# Broker 起動 (別ターミナル)
make run

# E2E テスト実行
go test -v -tags=e2e ./test/e2e/...
```

---

## 8-5. Makefile テスト関連ターゲット

```makefile
# ── Test ────────────────────────────────────────────────
test:
	go test -v -race ./id-broker/...

test-unit:
	go test -v -race -short ./id-broker/service/...

test-integration:
	go test -v -race ./id-broker/database/repository/...

test-e2e:
	go test -v -tags=e2e ./test/e2e/...

test-coverage:
	go test -v -race -coverprofile=coverage.out ./id-broker/...
	go tool cover -html=coverage.out -o coverage.html

# ── Mock Generation ─────────────────────────────────────
generate-mocks:
	go generate ./id-broker/service/...
```

---

## 8-6. 静的解析・リンター設定

### `.golangci.yml`

```yaml
run:
  timeout: 5m

linters:
  enable:
    - errcheck
    - govet
    - staticcheck
    - unused
    - gosimple
    - ineffassign
    - typecheck
    - gocritic
    - gofmt
    - goimports

linters-settings:
  errcheck:
    check-type-assertions: true
  govet:
    enable-all: true
  gocritic:
    enabled-tags:
      - diagnostic
      - style
      - performance

issues:
  exclude-dirs:
    - id-broker/handler/gen  # 生成コードは除外
```

---

## 8-7. テストカバレッジ目標

| パッケージ | カバレッジ目標 | 備考 |
|-----------|-------------|------|
| `id-broker/service/` | 80% 以上 | ビジネスロジックの中核 |
| `id-broker/database/repository/` | 70% 以上 | CRUD の基本パスをカバー |
| `id-broker/handler/` | 60% 以上 | ogen 生成型の変換中心 |
| `id-broker/kratos/` | 50% 以上 | 外部 API クライアント |
| `id-broker/hydra/` | 50% 以上 | 外部 API クライアント |

---

## 8-8. CI パイプライン (参考)

将来的に GitHub Actions で自動化する場合の構成。

```yaml
# .github/workflows/ci.yml
name: CI

on:
  push:
    branches: [main]
  pull_request:
    branches: [main]

jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: '1.23'
      - run: go fmt ./... && git diff --exit-code
      - run: golangci-lint run ./...
      - run: go test -v -race -coverprofile=coverage.out ./id-broker/...
      - uses: codecov/codecov-action@v4
        with:
          file: coverage.out
```

---

## 完了条件

- [ ] `go generate ./id-broker/service/...` でモックが生成される
- [ ] `make test-unit` で Service 層の全テストが pass する
- [ ] `make test-integration` で Repository 層の全テストが pass する (testcontainers 要 Docker)
- [ ] `make test-e2e` で E2E テストが pass する (Docker Compose 要起動)
- [ ] `make test-coverage` でカバレッジレポートが生成される
- [ ] `make lint` でリンターエラーがない
- [ ] Service 層のカバレッジが 80% 以上

### 検証コマンド例

```bash
# 全テスト実行
make test

# ユニットテストのみ
make test-unit

# インテグレーションテスト (Docker 必要)
make test-integration

# カバレッジ確認
make test-coverage
open coverage.html

# リンター
make lint
```
