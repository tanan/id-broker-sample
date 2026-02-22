package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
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
	Sub   string
	Email string
}

// ExchangeCodeForToken は authorization code をトークンに交換する。
//
// Parameters:
//   - ctx: Context for cancellation and deadlines
//   - cfg: テナントの IdP 接続設定
//   - code: 外部 IdP から受け取った authorization code
//
// Returns:
//   - *IdpTokenResponse: アクセストークンと ID トークン
//   - error: 通信エラーまたはトークン交換失敗
func ExchangeCodeForToken(ctx context.Context, httpClient *http.Client, cfg *domainmodel.IdpConfig, code string) (*IdpTokenResponse, error) {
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

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("token exchange: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read token response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("token exchange failed: status %d: %s", resp.StatusCode, string(respBody))
	}

	var tokenResp IdpTokenResponse
	if err := json.Unmarshal(respBody, &tokenResp); err != nil {
		return nil, fmt.Errorf("decode token response: %w", err)
	}

	return &tokenResp, nil
}

// ParseIDToken は id_token (JWT) をデコードしてユーザー情報を抽出する。
//
// 注意: 本実装では署名検証を省略している。
// 本番環境では JWKS エンドポイントから公開鍵を取得し署名検証を行うこと。
//
// Parameters:
//   - idToken: JWT 形式の ID トークン
//
// Returns:
//   - *IdpUserInfo: sub (外部 IdP ユーザー ID) と email
//   - error: JWT フォーマット不正やデコード失敗
func ParseIDToken(idToken string) (*IdpUserInfo, error) {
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
