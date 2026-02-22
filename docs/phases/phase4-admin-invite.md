# Phase 4: Admin 招待 API (`POST /admin/invite`)

## 概要

管理者がユーザーを招待する API を実装する。email とロールを受け取り、テナント判定 → ULID 生成 → Kratos Identity 作成 → Broker DB 保存の一連のフローを処理する。

---

## 4-1. シーケンス図

```
Admin → Broker: POST /admin/invite { email, role }
Broker → Broker: email ドメインから tenant_id を解決
Broker → Broker: ULID で user_id を生成
Broker → Kratos: POST /admin/identities (email, tenant_id, user_id)
Kratos → Broker: { id: kratos_user_id }
Broker → DB: BEGIN
Broker → DB: INSERT users (user_id, tenant_id, email, status=invited)
Broker → DB: INSERT kratos_user_mapping (user_id, kratos_user_id)
Broker → DB: INSERT user_roles (user_id, role)
Broker → DB: COMMIT
Broker → Admin: 201 { user_id, email, tenant_id, status: "invited" }
```

---

## 4-2. Kratos クライアント実装

### `id-broker/kratos/client.go`

```go
package kratos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// KratosClient は Kratos Admin API のインターフェース。
// テスト時にモック差し替え可能。
type KratosClient interface {
	CreateIdentity(ctx context.Context, email, tenantID, userID string) (kratosUserID string, err error)
}

type client struct {
	adminURL   string
	httpClient *http.Client
}

// NewClient は Kratos Admin API クライアントを生成する。
//
// Example:
//
//	c := kratos.NewClient("http://localhost:4434")
func NewClient(adminURL string) KratosClient {
	return &client{
		adminURL:   adminURL,
		httpClient: &http.Client{},
	}
}

type createIdentityRequest struct {
	SchemaID string               `json:"schema_id"`
	Traits   createIdentityTraits `json:"traits"`
	State    string               `json:"state"`
}

type createIdentityTraits struct {
	Email    string `json:"email"`
	TenantID string `json:"tenant_id"`
	UserID   string `json:"user_id"`
}

type createIdentityResponse struct {
	ID string `json:"id"`
}

func (c *client) CreateIdentity(ctx context.Context, email, tenantID, userID string) (string, error) {
	body := createIdentityRequest{
		SchemaID: "default",
		Traits: createIdentityTraits{
			Email:    email,
			TenantID: tenantID,
			UserID:   userID,
		},
		State: "active",
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal kratos request: %w", err)
	}

	url := fmt.Sprintf("%s/admin/identities", c.adminURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("create kratos request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("call kratos admin API: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read kratos response: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("kratos returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var result createIdentityResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("unmarshal kratos response: %w", err)
	}

	return result.ID, nil
}
```

---

## 4-3. User Service 実装

### `id-broker/service/user_service.go`

```go
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/tanan/id-broker-sample/id-broker/database/repository"
	"github.com/tanan/id-broker-sample/id-broker/database/uow"
	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
	"github.com/tanan/id-broker-sample/id-broker/kratos"
	"github.com/tanan/id-broker-sample/id-broker/util"
)

var ErrNotFound = errors.New("not found")

type UserStatus = string

const (
	UserStatusInvited UserStatus = "invited"
	UserStatusActive  UserStatus = "active"
)

type InviteUserInput struct {
	Email string
	Role  string
}

type InviteUserOutput struct {
	UserID   string
	Email    string
	TenantID string
	Status   string
}

// UserService はユーザー関連のビジネスロジックを提供する。
type UserService struct {
	uow          uow.UnitOfWork
	kratosClient kratos.KratosClient
}

// NewUserService は新しい UserService を返す。
func NewUserService(uow uow.UnitOfWork, kratosClient kratos.KratosClient) *UserService {
	return &UserService{
		uow:          uow,
		kratosClient: kratosClient,
	}
}

// InviteUser はユーザー招待フローを実行する。
//
// フロー:
//  1. email ドメインから tenant_id を解決
//  2. ULID で user_id を生成
//  3. Kratos Admin API で Identity 作成
//  4. UoW トランザクション内で users, kratos_user_mapping, user_roles を作成
func (s *UserService) InviteUser(ctx context.Context, input InviteUserInput) (*InviteUserOutput, error) {
	// 1. email ドメインからテナント解決 (トランザクション外)
	domain := extractEmailDomain(input.Email)
	if domain == "" {
		return nil, fmt.Errorf("invalid email format: %s", input.Email)
	}

	repos := s.uow.NewRepositoryManager()
	tenant, err := repos.TenantRepo().FindByEmailDomain(ctx, domain)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("tenant for domain %q: %w", domain, ErrNotFound)
		}
		return nil, fmt.Errorf("find tenant: %w", err)
	}

	// 2. ULID 生成
	userID := util.NewULID()

	// 3. Kratos Identity 作成
	kratosUserID, err := s.kratosClient.CreateIdentity(ctx, input.Email, tenant.TenantID, userID)
	if err != nil {
		return nil, fmt.Errorf("create kratos identity: %w", err)
	}

	// 4. UoW トランザクション内で 3 テーブルに INSERT
	err = s.uow.Do(ctx, func(ctx context.Context, repos uow.RepositoryManager) error {
		if err := repos.UserRepo().Create(ctx, &domainmodel.User{
			UserID:   userID,
			TenantID: tenant.TenantID,
			Email:    input.Email,
			Status:   UserStatusInvited,
		}); err != nil {
			return err
		}

		if err := repos.KratosUserMappingRepo().Create(ctx, &domainmodel.KratosUserMapping{
			UserID:       userID,
			KratosUserID: kratosUserID,
		}); err != nil {
			return err
		}

		if err := repos.UserRoleRepo().Create(ctx, &domainmodel.UserRole{
			UserID: userID,
			Role:   input.Role,
		}); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("insert user records: %w", err)
	}

	return &InviteUserOutput{
		UserID:   userID,
		Email:    input.Email,
		TenantID: tenant.TenantID,
		Status:   UserStatusInvited,
	}, nil
}

func extractEmailDomain(email string) string {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 || parts[1] == "" {
		return ""
	}
	return parts[1]
}
```

---

## 4-4. Handler 実装

### `id-broker/handler/handler.go` (AdminInvite 部分)

ogen が生成する Handler インターフェースを実装する。

```go
package handler

import (
	"context"
	"errors"
	"log"

	api "github.com/tanan/id-broker-sample/id-broker/handler/generated"
	"github.com/tanan/id-broker-sample/id-broker/service"
)

// Handler は ogen 生成の Handler インターフェースを実装する。
//
// Phase 4 では AdminInviteUser と HealthCheck のみ実処理を行い、
// 残りのメソッドは 501 相当のスタブを返す。
type Handler struct {
	userService *service.UserService
}

// NewHandler は新しい Handler を返す。
func NewHandler(userService *service.UserService) *Handler {
	return &Handler{
		userService: userService,
	}
}

// AdminInviteUser は POST /admin/invite を処理する。
func (h *Handler) AdminInviteUser(ctx context.Context, req *api.InviteUserRequest) (api.AdminInviteUserRes, error) {
	out, err := h.userService.InviteUser(ctx, service.InviteUserInput{
		Email: req.GetEmail(),
		Role:  req.GetRole(),
	})
	if err != nil {
		log.Printf("InviteUser error: %v", err)

		if errors.Is(err, service.ErrNotFound) {
			return &api.AdminInviteUserNotFound{
				Error:   "not_found",
				Message: "tenant not found for email domain",
			}, nil
		}

		return &api.AdminInviteUserInternalServerError{
			Error:   "internal_error",
			Message: err.Error(),
		}, nil
	}

	return &api.InviteUserResponse{
		UserID:   out.UserID,
		Email:    out.Email,
		TenantID: out.TenantID,
		Status:   api.InviteUserResponseStatusInvited,
	}, nil
}
```

---

## 4-5. UnitOfWork インターフェース

`id-broker/database/uow/uow.go` でトランザクション境界を抽象化する。

```go
// UnitOfWork はトランザクション境界を抽象化する。
type UnitOfWork interface {
	Do(ctx context.Context, fn func(ctx context.Context, repos RepositoryManager) error) error
	NewRepositoryManager() RepositoryManager
}

// RepositoryManager はトランザクション内外で利用可能なリポジトリ群を提供する。
type RepositoryManager interface {
	UserRepo() repository.UserRepository
	TenantRepo() repository.TenantRepository
	KratosUserMappingRepo() repository.KratosUserMappingRepository
	UserRoleRepo() repository.UserRoleRepository
	ExternalIdpMappingRepo() repository.ExternalIdpMappingRepository
}
```

---

## 4-6. エラーケースの整理

| ケース | HTTP ステータス | エラーメッセージ |
|-------|----------------|-----------------|
| email ドメインに対応するテナントが見つからない | 404 | "tenant not found for domain" |
| Kratos Identity 作成失敗 | 500 | "failed to create identity" |
| DB トランザクション失敗 | 500 | "failed to invite user" |
| 同じ email + tenant で既にユーザーが存在 | 409 | "user already exists" |
| email フォーマット不正 | 400 | ogen バリデーションで処理 |

---

## 4-7. 補償トランザクションの検討

Kratos Identity 作成後に DB トランザクションが失敗した場合、Kratos 側に孤立した Identity が残る。

**Phase 4 時点の方針**: ログに警告を出力し、手動で対応可能とする。

**将来の改善案**:
- DB トランザクション失敗時に Kratos `DELETE /admin/identities/{id}` を呼び出す
- Outbox パターンで非同期に整合性を担保する

---

## 完了条件

- [x] `POST /admin/invite` が正常に動作する
- [x] email → テナント解決 → ULID 生成 → Kratos Identity 作成 → DB 保存の全フローが通る
- [x] レスポンスに `user_id`, `email`, `tenant_id`, `status: "invited"` が含まれる
- [x] DB に `users`, `kratos_user_mapping`, `user_roles` の各レコードが作成される
- [x] Kratos Admin API (`GET /admin/identities`) で作成された Identity が確認できる
- [x] 存在しないドメインの email で 404 が返る
- [x] 同じ email + tenant で 2 回招待すると適切なエラーが返る

### 検証コマンド例

```bash
# ユーザー招待
curl -s -X POST http://localhost:8080/admin/invite \
  -H "Content-Type: application/json" \
  -d '{"email": "user@internal.example.com", "role": "member"}' | jq .

# DB 確認
PGPASSWORD=broker psql -U broker -h localhost -d broker_db \
  -c "SELECT * FROM users;"

PGPASSWORD=broker psql -U broker -h localhost -d broker_db \
  -c "SELECT * FROM kratos_user_mapping;"

PGPASSWORD=broker psql -U broker -h localhost -d broker_db \
  -c "SELECT * FROM user_roles;"

# Kratos Identity 確認
curl -s http://localhost:4434/admin/identities | jq .
```
