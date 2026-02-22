package hydra

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
)

// HydraClient は Hydra Admin API のインターフェース。
// テスト時にモック差し替え可能。
type HydraClient interface {
	// GetLoginRequest は Hydra login challenge の状態を取得する。
	//
	// Parameters:
	//   - ctx: Context for cancellation and deadlines
	//   - challenge: Hydra login challenge 文字列
	//
	// Returns:
	//   - *domainmodel.HydraLoginRequest: challenge の状態 (skip, subject 等)
	//   - error: Hydra API 呼び出しに失敗した場合
	GetLoginRequest(ctx context.Context, challenge string) (*domainmodel.HydraLoginRequest, error)

	// AcceptLoginRequest は Hydra login challenge を accept し、リダイレクト URL を返す。
	//
	// Parameters:
	//   - ctx: Context for cancellation and deadlines
	//   - challenge: Hydra login challenge 文字列
	//   - subject: 認証済みユーザーの識別子 (userID)
	//
	// Returns:
	//   - string: Hydra が返すリダイレクト URL
	//   - error: Hydra API 呼び出しに失敗した場合
	AcceptLoginRequest(ctx context.Context, challenge, subject string) (redirectURL string, err error)

	// GetConsentRequest は consent challenge から Consent Request 情報を取得する。
	//
	// Parameters:
	//   - ctx: Context for cancellation and deadlines
	//   - challenge: Hydra consent challenge 文字列
	//
	// Returns:
	//   - *domainmodel.HydraConsentRequest: consent request の状態 (subject, requested_scope 等)
	//   - error: Hydra API 呼び出しに失敗した場合
	GetConsentRequest(ctx context.Context, challenge string) (*domainmodel.HydraConsentRequest, error)

	// AcceptConsentRequest は consent を受理し、カスタムクレーム付きでリダイレクト URL を返す。
	//
	// Parameters:
	//   - ctx: Context for cancellation and deadlines
	//   - challenge: Hydra consent challenge 文字列
	//   - grantScope: 許可するスコープ一覧
	//   - claims: id_token / access_token に埋め込むカスタムクレーム
	//
	// Returns:
	//   - string: Hydra が返すリダイレクト URL
	//   - error: Hydra API 呼び出しに失敗した場合
	AcceptConsentRequest(ctx context.Context, challenge string, grantScope []string, claims map[string]any) (redirectURL string, err error)
}

type client struct {
	adminURL   string
	httpClient *http.Client
}

// NewClient は Hydra Admin API クライアントを生成する。
//
// Example:
//
//	c := hydra.NewClient("http://localhost:4445")
//	req, err := c.GetLoginRequest(ctx, "challenge123")
func NewClient(adminURL string) HydraClient {
	return &client{
		adminURL:   adminURL,
		httpClient: &http.Client{},
	}
}

// getLoginResponse は GET /admin/oauth2/auth/requests/login のレスポンス。
type getLoginResponse struct {
	Challenge string `json:"challenge"`
	Subject   string `json:"subject"`
	Skip      bool   `json:"skip"`
}

func (c *client) GetLoginRequest(ctx context.Context, challenge string) (*domainmodel.HydraLoginRequest, error) {
	u := fmt.Sprintf("%s/admin/oauth2/auth/requests/login?login_challenge=%s",
		c.adminURL, url.QueryEscape(challenge))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("create hydra request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call hydra admin API: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read hydra response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hydra returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var result getLoginResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("unmarshal hydra response: %w", err)
	}

	return &domainmodel.HydraLoginRequest{
		Challenge: result.Challenge,
		Subject:   result.Subject,
		Skip:      result.Skip,
	}, nil
}

// acceptLoginRequest は PUT /admin/oauth2/auth/requests/login/accept のリクエストボディ。
type acceptLoginRequest struct {
	Subject     string `json:"subject"`
	Remember    bool   `json:"remember"`
	RememberFor int    `json:"remember_for"`
}

// acceptLoginResponse は PUT /admin/oauth2/auth/requests/login/accept のレスポンス。
type acceptLoginResponse struct {
	RedirectTo string `json:"redirect_to"`
}

func (c *client) AcceptLoginRequest(ctx context.Context, challenge, subject string) (string, error) {
	u := fmt.Sprintf("%s/admin/oauth2/auth/requests/login/accept?login_challenge=%s",
		c.adminURL, url.QueryEscape(challenge))

	body := acceptLoginRequest{
		Subject:     subject,
		Remember:    true,
		RememberFor: 3600,
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal hydra accept request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("create hydra accept request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("call hydra accept API: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read hydra accept response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("hydra accept returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var result acceptLoginResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("unmarshal hydra accept response: %w", err)
	}

	return result.RedirectTo, nil
}

// getConsentResponse は GET /admin/oauth2/auth/requests/consent のレスポンス。
type getConsentResponse struct {
	Challenge      string   `json:"challenge"`
	Subject        string   `json:"subject"`
	RequestedScope []string `json:"requested_scope"`
}

func (c *client) GetConsentRequest(ctx context.Context, challenge string) (*domainmodel.HydraConsentRequest, error) {
	u := fmt.Sprintf("%s/admin/oauth2/auth/requests/consent?consent_challenge=%s",
		c.adminURL, url.QueryEscape(challenge))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("create hydra consent request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call hydra consent API: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read hydra consent response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hydra consent returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var result getConsentResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("unmarshal hydra consent response: %w", err)
	}

	return &domainmodel.HydraConsentRequest{
		Challenge:      result.Challenge,
		Subject:        result.Subject,
		RequestedScope: result.RequestedScope,
	}, nil
}

// acceptConsentRequest は PUT /admin/oauth2/auth/requests/consent/accept のリクエストボディ。
type acceptConsentRequest struct {
	GrantScope  []string       `json:"grant_scope"`
	Session     consentSession `json:"session"`
	Remember    bool           `json:"remember"`
	RememberFor int            `json:"remember_for"`
}

type consentSession struct {
	IDToken     map[string]any `json:"id_token"`
	AccessToken map[string]any `json:"access_token"`
}

func (c *client) AcceptConsentRequest(ctx context.Context, challenge string, grantScope []string, claims map[string]any) (string, error) {
	u := fmt.Sprintf("%s/admin/oauth2/auth/requests/consent/accept?consent_challenge=%s",
		c.adminURL, url.QueryEscape(challenge))

	body := acceptConsentRequest{
		GrantScope: grantScope,
		Session: consentSession{
			IDToken:     claims,
			AccessToken: claims,
		},
		Remember:    true,
		RememberFor: 3600,
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal hydra consent accept request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("create hydra consent accept request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("call hydra consent accept API: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read hydra consent accept response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("hydra consent accept returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var result acceptLoginResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("unmarshal hydra consent accept response: %w", err)
	}

	return result.RedirectTo, nil
}
