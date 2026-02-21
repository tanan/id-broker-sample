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

### `internal/kratos/client.go`

```go
package kratos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// Client は Ory Kratos API のクライアント。
// Admin API (Identity 管理) と Public API (Login Flow) の両方を使用する。
type Client struct {
	adminURL   string // Admin API (e.g. http://localhost:4434)
	publicURL  string // Public API (e.g. http://localhost:4433)
	httpClient *http.Client
}

// NewClient は新しい Kratos Client を返す。
//
// Example:
//
//	client := kratos.NewClient("http://localhost:4434", "http://localhost:4433")
func NewClient(adminURL, publicURL string) *Client {
	return &Client{
		adminURL:   adminURL,
		publicURL:  publicURL,
		httpClient: &http.Client{},
	}
}

// createIdentityRequest は Kratos Identity 作成リクエストの構造体。
type createIdentityRequest struct {
	SchemaID string                 `json:"schema_id"`
	Traits   map[string]interface{} `json:"traits"`
}

// createIdentityResponse は Kratos Identity 作成レスポンスの構造体。
type createIdentityResponse struct {
	ID string `json:"id"`
}

// CreateIdentity は Kratos に新しい Identity を作成する。
//
// Kratos Admin API `POST /admin/identities` を呼び出し、
// email, tenant_id, user_id を traits に設定した Identity を作成する。
//
// Returns:
//   - kratosUserID: 作成された Identity の ID (UUID)
//   - err: エラー
func (c *Client) CreateIdentity(ctx context.Context, email, tenantID, userID string) (string, error) {
	reqBody := createIdentityRequest{
		SchemaID: "default",
		Traits: map[string]interface{}{
			"email":     email,
			"tenant_id": tenantID,
			"user_id":   userID,
		},
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	url := fmt.Sprintf("%s/admin/identities", c.adminURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	var result createIdentityResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}

	return result.ID, nil
}
```

---

## 4-3. User Service 実装

### `internal/service/user_service.go`

```go
package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/oklog/ulid/v2"
	"github.com/tanan/id-broker-sample/internal/domain"
)

// UserService はユーザー招待・管理のビジネスロジックを提供する。
type UserService struct {
	tenantRepo        TenantRepository
	userRepo          UserRepository
	kratosMappingRepo KratosUserMappingRepository
	userRoleRepo      UserRoleRepository
	kratosClient      KratosClient
	txManager         TxManagerInterface
}

// NewUserService は新しい UserService を返す。
func NewUserService(
	tenantRepo TenantRepository,
	userRepo UserRepository,
	kratosMappingRepo KratosUserMappingRepository,
	userRoleRepo UserRoleRepository,
	kratosClient KratosClient,
	txManager TxManagerInterface,
) *UserService {
	return &UserService{
		tenantRepo:        tenantRepo,
		userRepo:          userRepo,
		kratosMappingRepo: kratosMappingRepo,
		userRoleRepo:      userRoleRepo,
		kratosClient:      kratosClient,
		txManager:         txManager,
	}
}

// InviteUserInput は InviteUser の入力パラメータ。
type InviteUserInput struct {
	Email string
	Role  string
}

// InviteUserOutput は InviteUser の出力。
type InviteUserOutput struct {
	UserID   string
	Email    string
	TenantID string
	Status   domain.UserStatus
}

// InviteUser はユーザー招待フローを実行する。
//
// フロー:
//  1. email ドメインから tenant_id を解決
//  2. ULID で user_id を生成
//  3. Kratos Admin API で Identity 作成
//  4. DB トランザクション内で users, kratos_user_mapping, user_roles を作成
func (s *UserService) InviteUser(ctx context.Context, input InviteUserInput) (*InviteUserOutput, error) {
	// 1. email ドメインからテナント解決
	emailDomain := extractEmailDomain(input.Email)
	tenant, err := s.tenantRepo.FindByDomain(ctx, emailDomain)
	if err != nil {
		return nil, fmt.Errorf("resolve tenant: %w", err)
	}

	// 2. ULID 生成
	userID := ulid.Make().String()

	// 3. Kratos Identity 作成
	kratosUserID, err := s.kratosClient.CreateIdentity(ctx, input.Email, tenant.TenantID, userID)
	if err != nil {
		return nil, fmt.Errorf("create kratos identity: %w", err)
	}

	// 4. DB トランザクション
	user := &domain.User{
		UserID:   userID,
		TenantID: tenant.TenantID,
		Email:    input.Email,
		Status:   domain.UserStatusInvited,
	}

	err = s.txManager.RunInTx(ctx, func(ctx context.Context) error {
		if err := s.userRepo.Create(ctx, user); err != nil {
			return fmt.Errorf("create user: %w", err)
		}

		mapping := &domain.KratosUserMapping{
			UserID:       userID,
			KratosUserID: kratosUserID,
		}
		if err := s.kratosMappingRepo.Create(ctx, mapping); err != nil {
			return fmt.Errorf("create kratos mapping: %w", err)
		}

		role := &domain.UserRole{
			UserID: userID,
			Role:   input.Role,
		}
		if err := s.userRoleRepo.Create(ctx, role); err != nil {
			return fmt.Errorf("create user role: %w", err)
		}

		return nil
	})
	if err != nil {
		// TODO: Kratos Identity のロールバック (compensating transaction) を検討
		return nil, fmt.Errorf("invite user tx: %w", err)
	}

	return &InviteUserOutput{
		UserID:   userID,
		Email:    input.Email,
		TenantID: tenant.TenantID,
		Status:   domain.UserStatusInvited,
	}, nil
}

// extractEmailDomain は email アドレスからドメイン部分を抽出する。
// auth_service.go と共有するヘルパー関数。
func extractEmailDomain(email string) string {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 {
		return ""
	}
	return parts[1]
}
```

---

## 4-4. Handler 実装

### `internal/handler/handler.go` (AdminInvite 部分)

ogen が生成する Handler インターフェースを実装する。

```go
package handler

import (
	"context"

	ogen "github.com/tanan/id-broker-sample/id-broker/handler/gen"
	"github.com/tanan/id-broker-sample/internal/service"
)

// Handler は ogen 生成の Handler インターフェースを実装する。
type Handler struct {
	userService    *service.UserService
	authService    *service.AuthService
	consentService *service.ConsentService
}

// NewHandler は新しい Handler を返す。
func NewHandler(
	userService *service.UserService,
	authService *service.AuthService,
	consentService *service.ConsentService,
) *Handler {
	return &Handler{
		userService:    userService,
		authService:    authService,
		consentService: consentService,
	}
}

// AdminInviteInviteUser は POST /admin/invite を処理する。
//
// フロー:
//  1. リクエストバリデーション (ogen が自動実行)
//  2. UserService.InviteUser() を呼び出し
//  3. レスポンス返却
func (h *Handler) AdminInviteInviteUser(ctx context.Context, req *ogen.InviteUserRequest) (*ogen.InviteUserResponse, error) {
	output, err := h.userService.InviteUser(ctx, service.InviteUserInput{
		Email: req.Email,
		Role:  req.Role,
	})
	if err != nil {
		// TODO: エラーの種類に応じて適切なステータスコードを返す
		return nil, err
	}

	return &ogen.InviteUserResponse{
		UserID:   output.UserID,
		Email:    output.Email,
		TenantID: output.TenantID,
		Status:   ogen.InviteUserResponseStatusInvited,
	}, nil
}
```

---

## 4-5. TxManager インターフェース

トランザクションマネージャーをモック可能にするためのインターフェース。

### `internal/service/interfaces.go` に追加

```go
// TxManagerInterface はトランザクション管理のインターフェースを定義する。
type TxManagerInterface interface {
	// RunInTx はトランザクション内で fn を実行する。
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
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

- [ ] `POST /admin/invite` が正常に動作する
- [ ] email → テナント解決 → ULID 生成 → Kratos Identity 作成 → DB 保存の全フローが通る
- [ ] レスポンスに `user_id`, `email`, `tenant_id`, `status: "invited"` が含まれる
- [ ] DB に `users`, `kratos_user_mapping`, `user_roles` の各レコードが作成される
- [ ] Kratos Admin API (`GET /admin/identities`) で作成された Identity が確認できる
- [ ] 存在しないドメインの email で 404 が返る
- [ ] 同じ email + tenant で 2 回招待すると適切なエラーが返る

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
