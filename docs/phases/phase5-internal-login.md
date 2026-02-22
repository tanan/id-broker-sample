# Phase 5: 内部ログインフロー (`POST /login` + `POST /password-login`)

## 概要

ユーザーの email から認証方式（内部/外部）を判定する `/login` エンドポイントと、Kratos によるパスワード認証を行う `/password-login` エンドポイントを実装する。

---

## 5-1. POST /login シーケンス図

```
Browser → Hydra: /oauth2/auth (Authorization Code Flow 開始)
Hydra → Broker: redirect with login_challenge
Browser → UI: GET /login 画面表示
User → UI: email 入力
UI → Broker: POST /login { email, login_challenge }

Broker → Hydra: GET /admin/oauth2/auth/requests/login?challenge=xxx
Hydra → Broker: { challenge, skip, subject }

alt skip == true (既にログイン済み)
    Broker → Hydra: PUT /admin/oauth2/auth/requests/login/accept { subject }
    Hydra → Broker: { redirect_to }
    Broker → UI: 200 { redirect_url }
else
    Broker → DB: email ドメインからテナント判定
    Broker → DB: ユーザー情報取得 (user_id, status, auth_method)

    alt auth_method == "internal"
        Broker → UI: 200 { auth_method: "internal", login_challenge }
    else auth_method == "external"
        Broker → Broker: External IdP リダイレクト URL 構築
        Broker → UI: 200 { auth_method: "external", redirect_url }
    end
end
```

---

## 5-2. POST /password-login シーケンス図

```
UI → Broker: POST /password-login { email, password, login_challenge }
Broker → Kratos: パスワード検証 (Login Flow API)
Kratos → Broker: { session, identity.id = kratos_user_id }

Broker → DB: kratos_user_id → user_id 解決 (kratos_user_mapping)
Broker → DB: user 情報取得

alt status == "invited"
    Broker → DB: UPDATE users SET status = 'active'
end

Broker → Hydra: PUT /admin/oauth2/auth/requests/login/accept { subject: user_id }
Hydra → Broker: { redirect_to }
Broker → UI: 200 { redirect_url }
```

---

## 5-3. Hydra クライアント実装

### `id-broker/hydra/client.go`

```go
package hydra

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
)

// Client は Ory Hydra Admin API のクライアント。
type Client struct {
	adminURL   string
	httpClient *http.Client
}

// NewClient は新しい Hydra Client を返す。
//
// Example:
//
//	client := hydra.NewClient("http://localhost:4445")
func NewClient(adminURL string) *Client {
	return &Client{
		adminURL:   adminURL,
		httpClient: &http.Client{},
	}
}

// GetLoginRequest は login_challenge から Login Request 情報を取得する。
//
// Hydra Admin API `GET /admin/oauth2/auth/requests/login` を呼び出す。
func (c *Client) GetLoginRequest(ctx context.Context, challenge string) (*domainmodel.HydraLoginRequest, error) {
	u := fmt.Sprintf("%s/admin/oauth2/auth/requests/login?challenge=%s",
		c.adminURL, url.QueryEscape(challenge))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	var result struct {
		Challenge string `json:"challenge"`
		Subject   string `json:"subject"`
		Skip      bool   `json:"skip"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return &domainmodel.HydraLoginRequest{
		Challenge: result.Challenge,
		Subject:   result.Subject,
		Skip:      result.Skip,
	}, nil
}

// AcceptLoginRequest は Login Request を受理し、リダイレクト URL を返す。
//
// Hydra Admin API `PUT /admin/oauth2/auth/requests/login/accept` を呼び出す。
func (c *Client) AcceptLoginRequest(ctx context.Context, challenge, subject string) (string, error) {
	body := map[string]interface{}{
		"subject":     subject,
		"remember":    true,
		"remember_for": 3600,
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	u := fmt.Sprintf("%s/admin/oauth2/auth/requests/login/accept?challenge=%s",
		c.adminURL, url.QueryEscape(challenge))

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	var result struct {
		RedirectTo string `json:"redirect_to"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}

	return result.RedirectTo, nil
}
```

---

## 5-4. Kratos パスワード検証の追加

### `id-broker/kratos/client.go` に追加

```go
// VerifyPassword は Kratos の Login Flow API でパスワードを検証する。
//
// 注意: /self-service/login/* は Kratos の Public API (4433) のエンドポイントである。
// Admin API (4434) とは異なるため、publicURL を使用する。
//
// フロー:
//  1. GET /self-service/login/api で Login Flow を作成
//  2. POST /self-service/login?flow=xxx で identifier + password を送信
//  3. 成功時に kratos_user_id (identity.id) を返す
func (c *Client) VerifyPassword(ctx context.Context, email, password string) (string, error) {
	// Step 1: Login Flow 作成 (Public API)
	flowURL := fmt.Sprintf("%s/self-service/login/api", c.publicURL)
	flowReq, err := http.NewRequestWithContext(ctx, http.MethodGet, flowURL, nil)
	if err != nil {
		return "", fmt.Errorf("create flow request: %w", err)
	}

	flowResp, err := c.httpClient.Do(flowReq)
	if err != nil {
		return "", fmt.Errorf("create login flow: %w", err)
	}
	defer flowResp.Body.Close()

	var flow struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(flowResp.Body).Decode(&flow); err != nil {
		return "", fmt.Errorf("decode flow: %w", err)
	}

	// Step 2: パスワード検証 (Public API)
	loginBody := map[string]interface{}{
		"method":     "password",
		"identifier": email,
		"password":   password,
	}

	loginBytes, err := json.Marshal(loginBody)
	if err != nil {
		return "", fmt.Errorf("marshal login body: %w", err)
	}

	loginURL := fmt.Sprintf("%s/self-service/login?flow=%s", c.publicURL, flow.ID)
	loginReq, err := http.NewRequestWithContext(ctx, http.MethodPost, loginURL, bytes.NewReader(loginBytes))
	if err != nil {
		return "", fmt.Errorf("create login request: %w", err)
	}
	loginReq.Header.Set("Content-Type", "application/json")

	loginResp, err := c.httpClient.Do(loginReq)
	if err != nil {
		return "", fmt.Errorf("verify password: %w", err)
	}
	defer loginResp.Body.Close()

	if loginResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("authentication failed: status %d", loginResp.StatusCode)
	}

	var session struct {
		Session struct {
			Identity struct {
				ID string `json:"id"`
			} `json:"identity"`
		} `json:"session"`
	}
	if err := json.NewDecoder(loginResp.Body).Decode(&session); err != nil {
		return "", fmt.Errorf("decode session: %w", err)
	}

	return session.Session.Identity.ID, nil
}
```

---

## 5-5. Auth Service 実装

### `id-broker/service/auth_service.go`

```go
package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
)

// AuthService は認証フローのビジネスロジックを提供する。
type AuthService struct {
	tenantRepo        TenantRepository
	userRepo          UserRepository
	kratosMappingRepo KratosUserMappingRepository
	extIdpMappingRepo ExternalIdpMappingRepository
	kratosClient      KratosClient
	hydraClient       HydraClient
}

// NewAuthService は新しい AuthService を返す。
func NewAuthService(
	tenantRepo TenantRepository,
	userRepo UserRepository,
	kratosMappingRepo KratosUserMappingRepository,
	extIdpMappingRepo ExternalIdpMappingRepository,
	kratosClient KratosClient,
	hydraClient HydraClient,
) *AuthService {
	return &AuthService{
		tenantRepo:        tenantRepo,
		userRepo:          userRepo,
		kratosMappingRepo: kratosMappingRepo,
		extIdpMappingRepo: extIdpMappingRepo,
		kratosClient:      kratosClient,
		hydraClient:       hydraClient,
	}
}

// DetermineAuthMethodInput は DetermineAuthMethod の入力。
type DetermineAuthMethodInput struct {
	Email          string
	LoginChallenge string
}

// DetermineAuthMethodOutput は DetermineAuthMethod の出力。
type DetermineAuthMethodOutput struct {
	AuthMethod     string  // "internal" or "external"
	RedirectURL    *string // external の場合のみ non-nil
	LoginChallenge *string // internal の場合のみ non-nil
}

// DetermineAuthMethod は email と login_challenge から認証方式を判定する。
//
// フロー:
//  1. Hydra から login_challenge の情報を取得
//  2. skip==true の場合は既にログイン済みなので accept して redirect
//  3. email ドメインからテナント判定
//  4. auth_method に応じたレスポンスを返す
func (s *AuthService) DetermineAuthMethod(ctx context.Context, input DetermineAuthMethodInput) (*DetermineAuthMethodOutput, error) {
	// 1. Hydra Login Request 取得
	loginReq, err := s.hydraClient.GetLoginRequest(ctx, input.LoginChallenge)
	if err != nil {
		return nil, fmt.Errorf("get login request: %w", err)
	}

	// 2. Skip チェック (既にログイン済み)
	if loginReq.Skip {
		redirectURL, err := s.hydraClient.AcceptLoginRequest(ctx, input.LoginChallenge, loginReq.Subject)
		if err != nil {
			return nil, fmt.Errorf("accept login (skip): %w", err)
		}
		return &DetermineAuthMethodOutput{
			RedirectURL: &redirectURL,
		}, nil
	}

	// 3. テナント判定
	emailDomain := extractEmailDomain(input.Email)
	tenant, err := s.tenantRepo.FindByEmailDomain(ctx, emailDomain)
	if err != nil {
		return nil, fmt.Errorf("resolve tenant: %w", err)
	}

	// 4. 認証方式に応じたレスポンス
	switch tenant.AuthMethod {
	case "internal":
		challenge := input.LoginChallenge
		return &DetermineAuthMethodOutput{
			AuthMethod:     "internal",
			LoginChallenge: &challenge,
		}, nil

	case "external":
		if tenant.IdpConfig == nil {
			return nil, fmt.Errorf("external auth configured but idp_config is nil for tenant %s", tenant.TenantID)
		}
		redirectURL := buildExternalIdpRedirectURL(tenant.IdpConfig, input.LoginChallenge)
		return &DetermineAuthMethodOutput{
			AuthMethod:  "external",
			RedirectURL: &redirectURL,
		}, nil

	default:
		return nil, fmt.Errorf("unknown auth method: %s", tenant.AuthMethod)
	}
}

// PasswordLoginInput は PasswordLogin の入力。
type PasswordLoginInput struct {
	Email          string
	Password       string
	LoginChallenge string
}

// PasswordLoginOutput は PasswordLogin の出力。
type PasswordLoginOutput struct {
	RedirectURL string
}

// PasswordLogin は内部認証 (Kratos パスワード検証) を実行する。
//
// フロー:
//  1. Kratos でパスワード検証 → kratos_user_id 取得
//  2. kratos_user_id から user_id を解決
//  3. invited なら active に更新
//  4. Hydra login accept → リダイレクト URL 返却
func (s *AuthService) PasswordLogin(ctx context.Context, input PasswordLoginInput) (*PasswordLoginOutput, error) {
	// 1. Kratos パスワード検証
	kratosUserID, err := s.kratosClient.VerifyPassword(ctx, input.Email, input.Password)
	if err != nil {
		return nil, fmt.Errorf("verify password: %w", err)
	}

	// 2. kratos_user_id → user_id 解決
	mapping, err := s.kratosMappingRepo.FindByKratosUserID(ctx, kratosUserID)
	if err != nil {
		return nil, fmt.Errorf("find kratos mapping: %w", err)
	}

	// 3. ステータス更新
	user, err := s.userRepo.FindByID(ctx, mapping.UserID)
	if err != nil {
		return nil, fmt.Errorf("find user: %w", err)
	}

	if user.Status == service.UserStatusInvited {
		if err := s.userRepo.UpdateStatus(ctx, user.UserID, service.UserStatusActive); err != nil {
			return nil, fmt.Errorf("update user status: %w", err)
		}
	}

	// 4. Hydra Login Accept
	redirectURL, err := s.hydraClient.AcceptLoginRequest(ctx, input.LoginChallenge, user.UserID)
	if err != nil {
		return nil, fmt.Errorf("accept login request: %w", err)
	}

	return &PasswordLoginOutput{
		RedirectURL: redirectURL,
	}, nil
}

// extractEmailDomain は email からドメイン部分を抽出する。
func extractEmailDomain(email string) string {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 {
		return ""
	}
	return parts[1]
}

// buildExternalIdpRedirectURL は外部 IdP へのリダイレクト URL を構築する。
//
// state パラメータに login_challenge をエンコードし、
// コールバック時に復元可能にする。
func buildExternalIdpRedirectURL(cfg *domain.IdpConfig, loginChallenge string) string {
	params := url.Values{
		"client_id":     {cfg.ClientID},
		"redirect_uri":  {cfg.RedirectURL},
		"response_type": {"code"},
		"scope":         {strings.Join(cfg.Scopes, " ")},
		"state":         {loginChallenge}, // state に login_challenge を埋め込む
	}
	return fmt.Sprintf("%s?%s", cfg.AuthURL, params.Encode())
}
```

> **Phase 7 での変更予告**: `buildExternalIdpRedirectURL` は Phase 7 で StateEncoder を使った署名付き state に対応したメソッドに書き換わる。Phase 5 時点では login_challenge を直接 state に埋め込む簡易版で実装し、Phase 7 で HMAC 署名付きに更新する。

---

## 5-6. Handler 実装

### `id-broker/handler/handler.go` に追加

```go
// LoginDetermineAuthMethod は POST /login を処理する。
func (h *Handler) LoginDetermineAuthMethod(ctx context.Context, req *ogen.LoginRequest) (*ogen.LoginResponse, error) {
	output, err := h.authService.DetermineAuthMethod(ctx, service.DetermineAuthMethodInput{
		Email:          req.Email,
		LoginChallenge: req.LoginChallenge,
	})
	if err != nil {
		return nil, err
	}

	resp := &ogen.LoginResponse{}

	if output.RedirectURL != nil {
		resp.RedirectURL = ogen.NewOptString(*output.RedirectURL)
	}
	if output.LoginChallenge != nil {
		resp.LoginChallenge = ogen.NewOptString(*output.LoginChallenge)
	}
	if output.AuthMethod != "" {
		resp.AuthMethod = ogen.AuthMethod(output.AuthMethod)
	}

	return resp, nil
}

// PasswordLoginPasswordLogin は POST /password-login を処理する。
func (h *Handler) PasswordLoginPasswordLogin(ctx context.Context, req *ogen.PasswordLoginRequest) (*ogen.PasswordLoginResponse, error) {
	output, err := h.authService.PasswordLogin(ctx, service.PasswordLoginInput{
		Email:          req.Email,
		Password:       req.Password,
		LoginChallenge: req.LoginChallenge,
	})
	if err != nil {
		return nil, err
	}

	return &ogen.PasswordLoginResponse{
		RedirectURL: output.RedirectURL,
	}, nil
}
```

---

## 5-7. エラーケースの整理

### POST /login

| ケース | HTTP ステータス | 説明 |
|-------|----------------|------|
| login_challenge 不正 | 400 | Hydra が challenge を認識できない |
| email ドメインのテナントが未登録 | 404 | テナントが見つからない |
| external テナントだが idp_config が null | 500 | 設定不備 |

### POST /password-login

| ケース | HTTP ステータス | 説明 |
|-------|----------------|------|
| パスワード不正 | 401 | Kratos が認証失敗 |
| kratos_user_id に対応する Broker ユーザーなし | 404 | マッピング未登録 |
| Hydra accept 失敗 | 500 | Hydra 通信エラー |

---

## 完了条件

- [ ] `POST /login` で internal テナントの email → `{ auth_method: "internal", login_challenge }` が返る
- [ ] `POST /login` で external テナントの email → `{ auth_method: "external", redirect_url }` が返る
- [ ] `POST /login` で skip=true の場合 → `{ redirect_url }` が返る
- [ ] `POST /password-login` で正しいパスワード → `{ redirect_url }` が返る
- [ ] `POST /password-login` で invited ユーザーが active に更新される
- [ ] `POST /password-login` で不正なパスワード → 401 エラーが返る

### 検証コマンド例

```bash
# Hydra OAuth2 クライアント作成 (初回のみ)
hydra create oauth2-client \
  --endpoint http://localhost:4445 \
  --grant-type authorization_code \
  --response-type code \
  --scope openid,offline \
  --redirect-uri http://localhost:3000/callback \
  --name "Test Client"

# Login Request 開始 (ブラウザで)
# http://localhost:4444/oauth2/auth?client_id=xxx&response_type=code&scope=openid&redirect_uri=http://localhost:3000/callback

# POST /login テスト
curl -s -X POST http://localhost:8080/login \
  -H "Content-Type: application/json" \
  -d '{"email": "user@internal.example.com", "login_challenge": "xxx"}' | jq .

# POST /password-login テスト
curl -s -X POST http://localhost:8080/password-login \
  -H "Content-Type: application/json" \
  -d '{"email": "user@internal.example.com", "password": "test123", "login_challenge": "xxx"}' | jq .
```
