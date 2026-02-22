# Phase 6: Consent フロー (`POST /consent`)

## 概要

Hydra の consent_challenge を受け取り、ユーザーの tenant_id や roles をカスタムクレームとして付与した上で consent を受理する。これにより access_token / id_token にテナント情報・ロール情報が含まれる。

---

## 6-1. シーケンス図

```
Hydra → Broker: redirect with consent_challenge
Browser → Broker: POST /consent { consent_challenge }

Broker → Hydra: GET /admin/oauth2/auth/requests/consent?challenge=xxx
Hydra → Broker: { challenge, subject (= user_id), requested_scope }

Broker → DB: subject (user_id) → User 情報取得
DB → Broker: { user_id, tenant_id, email, status }

Broker → DB: user_id → Roles 取得
DB → Broker: [ { role: "admin" }, { role: "member" } ]

Broker → Hydra: PUT /admin/oauth2/auth/requests/consent/accept
    body: {
        grant_scope: requested_scope,
        session: {
            id_token: {
                tenant_id: "...",
                roles: ["admin", "member"],
                email: "..."
            },
            access_token: {
                tenant_id: "...",
                roles: ["admin", "member"]
            }
        }
    }
Hydra → Broker: { redirect_to }
Broker → Browser: 200 { redirect_url }
```

---

## 6-2. Hydra クライアント追加

### `id-broker/hydra/client.go` に追加

```go
// GetConsentRequest は consent_challenge から Consent Request 情報を取得する。
//
// Hydra Admin API `GET /admin/oauth2/auth/requests/consent` を呼び出す。
func (c *Client) GetConsentRequest(ctx context.Context, challenge string) (*domain.HydraConsentRequest, error) {
	u := fmt.Sprintf("%s/admin/oauth2/auth/requests/consent?challenge=%s",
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
		Challenge      string   `json:"challenge"`
		Subject        string   `json:"subject"`
		RequestedScope []string `json:"requested_scope"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return &domain.HydraConsentRequest{
		Challenge:      result.Challenge,
		Subject:        result.Subject,
		RequestedScope: result.RequestedScope,
	}, nil
}

// AcceptConsentRequest は Consent Request を受理し、リダイレクト URL を返す。
//
// Hydra Admin API `PUT /admin/oauth2/auth/requests/consent/accept` を呼び出す。
// カスタムクレーム (tenant_id, roles) を session に含める。
func (c *Client) AcceptConsentRequest(ctx context.Context, challenge string, grantScope []string, claims map[string]interface{}) (string, error) {
	body := map[string]interface{}{
		"grant_scope": grantScope,
		"session": map[string]interface{}{
			"id_token":     claims,
			"access_token": claims,
		},
		"remember":     true,
		"remember_for": 3600,
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	u := fmt.Sprintf("%s/admin/oauth2/auth/requests/consent/accept?challenge=%s",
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

## 6-3. Consent Service 実装

### `id-broker/service/consent_service.go`

```go
package service

import (
	"context"
	"fmt"
)

// ConsentService は Consent フローのビジネスロジックを提供する。
type ConsentService struct {
	userRepo     UserRepository
	userRoleRepo UserRoleRepository
	hydraClient  HydraClient
}

// NewConsentService は新しい ConsentService を返す。
func NewConsentService(
	userRepo UserRepository,
	userRoleRepo UserRoleRepository,
	hydraClient HydraClient,
) *ConsentService {
	return &ConsentService{
		userRepo:     userRepo,
		userRoleRepo: userRoleRepo,
		hydraClient:  hydraClient,
	}
}

// HandleConsentInput は HandleConsent の入力。
type HandleConsentInput struct {
	ConsentChallenge string
}

// HandleConsentOutput は HandleConsent の出力。
type HandleConsentOutput struct {
	RedirectURL string
}

// HandleConsent は Hydra の consent フローを処理する。
//
// フロー:
//  1. Hydra から consent request 情報を取得
//  2. subject (user_id) から User 情報を取得
//  3. user_id から roles を取得
//  4. カスタムクレームを構築し、Hydra consent accept を実行
//
// カスタムクレーム:
//   - tenant_id: テナント識別子
//   - roles: ユーザーのロール一覧
//   - email: メールアドレス
func (s *ConsentService) HandleConsent(ctx context.Context, input HandleConsentInput) (*HandleConsentOutput, error) {
	// 1. Consent Request 取得
	consentReq, err := s.hydraClient.GetConsentRequest(ctx, input.ConsentChallenge)
	if err != nil {
		return nil, fmt.Errorf("get consent request: %w", err)
	}

	// 2. User 情報取得
	user, err := s.userRepo.FindByID(ctx, consentReq.Subject)
	if err != nil {
		return nil, fmt.Errorf("find user: %w", err)
	}

	// 3. Roles 取得
	userRoles, err := s.userRoleRepo.FindByUserID(ctx, user.UserID)
	if err != nil {
		return nil, fmt.Errorf("find user roles: %w", err)
	}

	roles := make([]string, len(userRoles))
	for i, r := range userRoles {
		roles[i] = r.Role
	}

	// 4. カスタムクレームを構築して consent accept
	claims := map[string]interface{}{
		"tenant_id": user.TenantID,
		"roles":     roles,
		"email":     user.Email,
	}

	redirectURL, err := s.hydraClient.AcceptConsentRequest(
		ctx,
		input.ConsentChallenge,
		consentReq.RequestedScope,
		claims,
	)
	if err != nil {
		return nil, fmt.Errorf("accept consent request: %w", err)
	}

	return &HandleConsentOutput{
		RedirectURL: redirectURL,
	}, nil
}
```

---

## 6-4. Handler 実装

### `id-broker/handler/handler.go` に追加

```go
// ConsentHandleConsent は POST /consent を処理する。
func (h *Handler) ConsentHandleConsent(ctx context.Context, req *ogen.ConsentRequest) (*ogen.ConsentResponse, error) {
	output, err := h.consentService.HandleConsent(ctx, service.HandleConsentInput{
		ConsentChallenge: req.ConsentChallenge,
	})
	if err != nil {
		return nil, err
	}

	return &ogen.ConsentResponse{
		RedirectURL: output.RedirectURL,
	}, nil
}
```

---

## 6-5. トークンに含まれるカスタムクレーム

### id_token の例

```json
{
  "iss": "http://localhost:4444",
  "sub": "01JMXXXXXXXXXXXXXXXXX",
  "aud": ["client-id"],
  "exp": 1700000000,
  "iat": 1699996400,
  "tenant_id": "01JMXXXXXXXXXXXXXXXXXXXX01",
  "roles": ["admin", "member"],
  "email": "user@internal.example.com"
}
```

### access_token (introspection) の例

```json
{
  "active": true,
  "sub": "01JMXXXXXXXXXXXXXXXXX",
  "client_id": "client-id",
  "scope": "openid offline",
  "ext": {
    "tenant_id": "01JMXXXXXXXXXXXXXXXXXXXX01",
    "roles": ["admin", "member"]
  }
}
```

---

## 6-6. Consent スキップの検討

実装計画の初期段階では Consent 画面を表示せず自動承認する方式を採用する（ファーストパーティアプリケーション向け）。

将来サードパーティアプリケーション対応が必要になった場合は、Consent 画面の表示を追加する。

---

## 6-7. エラーケースの整理

| ケース | HTTP ステータス | 説明 |
|-------|----------------|------|
| consent_challenge 不正 | 400 | Hydra が challenge を認識できない |
| subject に対応するユーザーなし | 404 | DB にユーザーが存在しない |
| Hydra accept 失敗 | 500 | Hydra 通信エラー |

---

## 完了条件

- [ ] `POST /consent` が正常に動作する
- [ ] consent_challenge → ユーザー情報取得 → カスタムクレーム付与 → accept の全フローが通る
- [ ] Hydra から返されるリダイレクト URL がレスポンスに含まれる
- [ ] id_token に `tenant_id`, `roles`, `email` クレームが含まれる
- [ ] access_token の introspection で `tenant_id`, `roles` が取得できる
- [ ] Phase 5 の login フローと組み合わせて、login → consent → token 取得の一連のフローが成功する

### 検証コマンド例

```bash
# 全フローの E2E テスト
# 1. ブラウザで OAuth2 Authorization Code Flow を開始
# 2. POST /login → POST /password-login → redirect
# 3. POST /consent → redirect
# 4. authorization_code → token exchange

# Token introspection で確認
curl -s -X POST http://localhost:4445/admin/oauth2/introspect \
  -d "token=ACCESS_TOKEN_HERE" | jq .

# id_token をデコードして確認
echo "ID_TOKEN_HERE" | cut -d. -f2 | base64 -d | jq .
```
