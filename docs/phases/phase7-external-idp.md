# Phase 7: External IdP フロー (`GET /callback`)

## 概要

外部 IdP（Azure AD, Google Workspace, Okta 等）からの OAuth2 コールバックを処理し、外部ユーザーを Broker 内部の user_id にマッピングする。初回ログイン時は invited ユーザーとの紐付けを行い、status を active に更新する。

---

## 7-1. シーケンス図

```
External IdP → Browser: redirect with code + state
Browser → Broker: GET /callback?code=xxx&state=login_challenge

Broker → Broker: state から login_challenge を復元

Broker → Broker: テナント判定（state に含まれる情報 or DB 検索）
Broker → External IdP: POST /token (code → token exchange)
External IdP → Broker: { access_token, id_token }

Broker → Broker: id_token から external_sub, email 抽出

Broker → DB: SELECT FROM external_idp_mapping WHERE provider=? AND external_sub=?

alt マッピングが存在する (既存ユーザー)
    DB → Broker: { user_id }
else マッピングが存在しない (初回ログイン)
    Broker → DB: email + tenant_id でユーザー検索 (invited ユーザー)
    DB → Broker: { user_id, status: "invited" }

    Broker → DB: INSERT external_idp_mapping (user_id, provider, external_sub)
    Broker → DB: UPDATE users SET status = 'active'
end

Broker → Hydra: PUT /admin/oauth2/auth/requests/login/accept { subject: user_id }
Hydra → Broker: { redirect_to }
Broker → Browser: 302 redirect_to
```

---

## 7-2. State パラメータの設計

Phase 5 で External IdP にリダイレクトする際に `state` パラメータに `login_challenge` を埋め込む。

### 方式: JSON + Base64 エンコード

```go
// State に含む情報
// TenantDomain を使って FindByEmailDomain で検索可能にする（TenantID ではなく Domain を格納）
type CallbackState struct {
    LoginChallenge string `json:"lc"`
    TenantDomain   string `json:"td"`
    Provider       string `json:"p"`
}
```

**セキュリティ考慮事項**:
- state は改ざん防止のため HMAC で署名する
- 有効期限を設定する（10 分程度）
- Nonce を含めてリプレイ攻撃を防ぐ

### `id-broker/service/state.go`

```go
package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// CallbackState はコールバック時に復元する情報を保持する。
// TenantDomain を使って FindByEmailDomain で検索可能にする。
type CallbackState struct {
	LoginChallenge string `json:"lc"`
	TenantDomain   string `json:"td"`
	Provider       string `json:"p"`
	ExpiresAt      int64  `json:"exp"`
}

// StateEncoder は state パラメータのエンコード/デコードを行う。
type StateEncoder struct {
	secretKey []byte
}

// NewStateEncoder は新しい StateEncoder を返す。
func NewStateEncoder(secretKey string) *StateEncoder {
	return &StateEncoder{secretKey: []byte(secretKey)}
}

// Encode は CallbackState をエンコードする。
func (e *StateEncoder) Encode(state CallbackState) (string, error) {
	state.ExpiresAt = time.Now().Add(10 * time.Minute).Unix()

	payload, err := json.Marshal(state)
	if err != nil {
		return "", fmt.Errorf("marshal state: %w", err)
	}

	mac := hmac.New(sha256.New, e.secretKey)
	mac.Write(payload)
	sig := mac.Sum(nil)

	// payload + "." + signature (both base64)
	encoded := base64.URLEncoding.EncodeToString(payload) +
		"." + base64.URLEncoding.EncodeToString(sig)

	return encoded, nil
}

// Decode は state 文字列をデコード・検証する。
func (e *StateEncoder) Decode(raw string) (*CallbackState, error) {
	parts := strings.SplitN(raw, ".", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid state format")
	}

	payload, err := base64.URLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("decode payload: %w", err)
	}

	sig, err := base64.URLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode signature: %w", err)
	}

	// 署名検証
	mac := hmac.New(sha256.New, e.secretKey)
	mac.Write(payload)
	expectedSig := mac.Sum(nil)

	if !hmac.Equal(sig, expectedSig) {
		return nil, fmt.Errorf("invalid state signature")
	}

	var state CallbackState
	if err := json.Unmarshal(payload, &state); err != nil {
		return nil, fmt.Errorf("unmarshal state: %w", err)
	}

	// 有効期限チェック
	if time.Now().Unix() > state.ExpiresAt {
		return nil, fmt.Errorf("state expired")
	}

	return &state, nil
}
```

---

## 7-3. External IdP トークン交換

### `id-broker/service/idp_client.go`

```go
package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
)

// IdpTokenResponse は外部 IdP トークンエンドポイントのレスポンス。
type IdpTokenResponse struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
	TokenType   string `json:"token_type"`
}

// IdpUserInfo は id_token から抽出したユーザー情報。
type IdpUserInfo struct {
	Sub   string // 外部 IdP のユーザー識別子
	Email string
}

// ExchangeCodeForToken は authorization code をトークンに交換する。
func ExchangeCodeForToken(ctx context.Context, cfg *domainmodel.IdpConfig, code string) (*IdpTokenResponse, error) {
	data := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {cfg.RedirectURL},
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.TokenURL,
		strings.NewReader(data.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("token exchange: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("token exchange failed: status %d", resp.StatusCode)
	}

	var tokenResp IdpTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return nil, fmt.Errorf("decode token response: %w", err)
	}

	return &tokenResp, nil
}

// ParseIDToken は id_token (JWT) をデコードしてユーザー情報を抽出する。
//
// 注意: 本実装では署名検証を省略している。
// 本番環境では必ず JWKS を取得し署名検証を行うこと。
func ParseIDToken(idToken string) (*IdpUserInfo, error) {
	// JWT の payload 部分をデコード
	parts := strings.SplitN(idToken, ".", 3)
	if len(parts) != 3 {
		return nil, fmt.Errorf("invalid jwt format")
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode jwt payload: %w", err)
	}

	var claims struct {
		Sub   string `json:"sub"`
		Email string `json:"email"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("unmarshal jwt claims: %w", err)
	}

	return &IdpUserInfo{
		Sub:   claims.Sub,
		Email: claims.Email,
	}, nil
}
```

---

## 7-4. Auth Service に External Callback 処理を追加

### `id-broker/service/auth_service.go` に追加

```go
// HandleExternalCallbackInput は HandleExternalCallback の入力。
type HandleExternalCallbackInput struct {
	Code  string
	State string
}

// HandleExternalCallbackOutput は HandleExternalCallback の出力。
type HandleExternalCallbackOutput struct {
	RedirectURL string
}

// HandleExternalCallback は External IdP からのコールバックを処理する。
//
// フロー:
//  1. state をデコードし、login_challenge, tenant_id, provider を復元
//  2. テナントの idp_config を取得
//  3. code → token 交換 → id_token から sub, email を抽出
//  4. external_idp_mapping を検索
//     - 存在: 既存ユーザーの user_id を取得
//     - 不在: invited ユーザーを検索し、マッピング作成 + active 更新
//  5. Hydra login accept
func (s *AuthService) HandleExternalCallback(ctx context.Context, input HandleExternalCallbackInput) (*HandleExternalCallbackOutput, error) {
	// 1. State デコード
	state, err := s.stateEncoder.Decode(input.State)
	if err != nil {
		return nil, fmt.Errorf("decode state: %w", err)
	}

	// 2. テナント IdP 設定取得 (state には domain を格納している)
	tenant, err := s.tenantRepo.FindByEmailDomain(ctx, state.TenantDomain)
	if err != nil {
		return nil, fmt.Errorf("find tenant: %w", err)
	}
	if tenant.IdpConfig == nil {
		return nil, fmt.Errorf("idp_config is nil for tenant %s", tenant.TenantID)
	}

	// 3. Token 交換 + ユーザー情報抽出
	tokenResp, err := ExchangeCodeForToken(ctx, tenant.IdpConfig, input.Code)
	if err != nil {
		return nil, fmt.Errorf("exchange code: %w", err)
	}

	userInfo, err := ParseIDToken(tokenResp.IDToken)
	if err != nil {
		return nil, fmt.Errorf("parse id_token: %w", err)
	}

	// 4. マッピング検索
	var userID string
	mapping, err := s.extIdpMappingRepo.FindByProviderAndSub(ctx, state.Provider, userInfo.Sub)
	if err != nil {
		// "not found" 以外のエラーは上位に伝播
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("find external mapping: %w", err)
		}

		// マッピングが存在しない → 初回ログイン
		user, err := s.userRepo.FindByEmailAndTenant(ctx, userInfo.Email, tenant.TenantID)
		if err != nil {
			return nil, fmt.Errorf("find invited user: %w", err)
		}

		// マッピング作成
		newMapping := &domainmodel.ExternalIdpMapping{
			UserID:      user.UserID,
			Provider:    state.Provider,
			ExternalSub: userInfo.Sub,
		}
		if err := s.extIdpMappingRepo.Create(ctx, newMapping); err != nil {
			return nil, fmt.Errorf("create external mapping: %w", err)
		}

		// ステータス更新
		if user.Status == service.UserStatusInvited {
			if err := s.userRepo.UpdateStatus(ctx, user.UserID, service.UserStatusActive); err != nil {
				return nil, fmt.Errorf("update user status: %w", err)
			}
		}

		userID = user.UserID
	} else {
		userID = mapping.UserID
	}

	// 5. Hydra Login Accept
	redirectURL, err := s.hydraClient.AcceptLoginRequest(ctx, state.LoginChallenge, userID)
	if err != nil {
		return nil, fmt.Errorf("accept login request: %w", err)
	}

	return &HandleExternalCallbackOutput{
		RedirectURL: redirectURL,
	}, nil
}
```

---

## 7-5. Handler 実装

### `id-broker/handler/handler.go` に追加

```go
// CallbackHandleCallback は GET /callback を処理する。
//
// 302 リダイレクトで Hydra に戻す。
func (h *Handler) CallbackHandleCallback(ctx context.Context, params ogen.CallbackHandleCallbackParams) (*ogen.CallbackResponse, error) {
	output, err := h.authService.HandleExternalCallback(ctx, service.HandleExternalCallbackInput{
		Code:  params.Code,
		State: params.State,
	})
	if err != nil {
		return nil, err
	}

	return &ogen.CallbackResponse{
		Location: output.RedirectURL,
	}, nil
}
```

---

## 7-6. Phase 5 の修正: buildExternalIdpRedirectURL の更新

Phase 5 で実装した `buildExternalIdpRedirectURL` を StateEncoder を使った実装に更新する。

```go
// buildExternalIdpRedirectURL を更新
func (s *AuthService) buildExternalIdpRedirectURL(cfg *domainmodel.IdpConfig, loginChallenge, tenantDomain, provider string) (string, error) {
	state, err := s.stateEncoder.Encode(CallbackState{
		LoginChallenge: loginChallenge,
		TenantDomain:   tenantDomain,
		Provider:       provider,
	})
	if err != nil {
		return "", fmt.Errorf("encode state: %w", err)
	}

	params := url.Values{
		"client_id":     {cfg.ClientID},
		"redirect_uri":  {cfg.RedirectURL},
		"response_type": {"code"},
		"scope":         {strings.Join(cfg.Scopes, " ")},
		"state":         {state},
	}
	return fmt.Sprintf("%s?%s", cfg.AuthURL, params.Encode()), nil
}
```

AuthService の構造体に `stateEncoder` フィールドを追加:

```go
type AuthService struct {
	// ... 既存フィールド
	stateEncoder *StateEncoder
}
```

---

## 7-7. エラーケースの整理

| ケース | HTTP ステータス | 説明 |
|-------|----------------|------|
| state が不正 (署名検証失敗) | 400 | 改ざんされた state |
| state が有効期限切れ | 400 | 10 分以上経過 |
| code → token 交換失敗 | 502 | External IdP との通信エラー |
| id_token の sub/email が取得できない | 400 | 不正な id_token |
| invited ユーザーが見つからない | 404 | 招待されていない email |
| マッピング作成失敗 (重複) | 409 | 既にマッピングが存在する |

---

## 7-8. セキュリティ考慮事項

| 項目 | 対策 |
|------|------|
| state 改ざん | HMAC-SHA256 署名で検証 |
| state リプレイ | 有効期限 (10 分) で緩和。将来的に nonce + 使用済みチェックを追加 |
| id_token 署名検証 | Phase 7 では省略。本番環境では JWKS エンドポイントから公開鍵を取得し検証必須 |
| CSRF | state パラメータが CSRF トークンの役割を兼ねる |

---

## 完了条件

- [ ] `GET /callback?code=xxx&state=xxx` が正常に動作する
- [ ] 初回ログイン: invited ユーザーに external_idp_mapping が作成され、status が active に更新される
- [ ] 2 回目以降: 既存マッピングで user_id が解決される
- [ ] Hydra login accept が実行され、302 リダイレクトが返る
- [ ] state パラメータの署名検証が機能する
- [ ] 期限切れの state で 400 エラーが返る
- [ ] Phase 5 → Phase 7 → Phase 6 の外部認証フロー全体が通る

### 検証シナリオ

```
1. POST /admin/invite で external テナントのユーザーを招待
2. OAuth2 Authorization Code Flow を開始
3. POST /login で external テナント → redirect_url を取得
4. External IdP で認証 (モック or 実際の IdP)
5. GET /callback で Broker に戻る
6. external_idp_mapping が作成されることを確認
7. user status が active に更新されることを確認
8. Hydra redirect → consent → token 取得の一連フローを確認
```
