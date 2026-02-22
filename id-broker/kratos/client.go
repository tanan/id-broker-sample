package kratos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// KratosClient は Kratos API のインターフェース。
// テスト時にモック差し替え可能。
type KratosClient interface {
	// CreateIdentity は Kratos に新しい Identity を作成する。
	//
	// 成功時は Kratos 側で採番された Identity ID を返す。
	//
	// Parameters:
	//   - ctx: Context for cancellation and deadlines
	//   - email: ユーザーの email アドレス
	//   - tenantID: テナント ID
	//   - userID: アプリケーション側のユーザー ID
	//
	// Returns:
	//   - string: Kratos Identity ID (UUID)
	//   - error: Kratos API 呼び出しに失敗した場合
	CreateIdentity(ctx context.Context, email, tenantID, userID string) (kratosUserID string, err error)

	// VerifyPassword は Kratos でパスワード認証を行い、Identity ID を返す。
	//
	// Parameters:
	//   - ctx: Context for cancellation and deadlines
	//   - email: ユーザーの email アドレス
	//   - password: パスワード
	//
	// Returns:
	//   - string: Kratos Identity ID (UUID)
	//   - error: 認証失敗時は ErrInvalidCredentials、その他は API エラー
	VerifyPassword(ctx context.Context, email, password string) (kratosUserID string, err error)
}

// ErrInvalidCredentials はパスワード認証に失敗した場合に返すエラー。
var ErrInvalidCredentials = errors.New("invalid credentials")

type client struct {
	adminURL   string
	publicURL  string
	httpClient *http.Client
}

// NewClient は Kratos API クライアントを生成する。
//
// Example:
//
//	c := kratos.NewClient("http://localhost:4434", "http://localhost:4433")
//	kratosID, err := c.CreateIdentity(ctx, "user@example.com", "tenant123", "user456")
func NewClient(adminURL, publicURL string) KratosClient {
	return &client{
		adminURL:   adminURL,
		publicURL:  publicURL,
		httpClient: &http.Client{},
	}
}

// createIdentityRequest は Kratos Admin API POST /admin/identities のリクエストボディ。
type createIdentityRequest struct {
	SchemaID string                 `json:"schema_id"`
	Traits   createIdentityTraits   `json:"traits"`
	State    string                 `json:"state"`
}

type createIdentityTraits struct {
	Email    string `json:"email"`
	TenantID string `json:"tenant_id"`
	UserID   string `json:"user_id"`
}

// createIdentityResponse は Kratos Admin API POST /admin/identities の 201 レスポンス。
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

// loginFlowResponse は GET /self-service/login/api のレスポンス。
type loginFlowResponse struct {
	ID string `json:"id"`
}

// loginPasswordRequest は password method によるログインリクエスト。
type loginPasswordRequest struct {
	Method     string `json:"method"`
	Identifier string `json:"identifier"`
	Password   string `json:"password"`
}

// loginPasswordResponse は password ログインの成功レスポンス。
type loginPasswordResponse struct {
	Session struct {
		Identity struct {
			ID string `json:"id"`
		} `json:"identity"`
	} `json:"session"`
}

func (c *client) VerifyPassword(ctx context.Context, email, password string) (string, error) {
	// 1. ログインフローを初期化
	flowURL := fmt.Sprintf("%s/self-service/login/api", c.publicURL)
	flowReq, err := http.NewRequestWithContext(ctx, http.MethodGet, flowURL, nil)
	if err != nil {
		return "", fmt.Errorf("create login flow request: %w", err)
	}

	flowResp, err := c.httpClient.Do(flowReq)
	if err != nil {
		return "", fmt.Errorf("init login flow: %w", err)
	}
	defer flowResp.Body.Close()

	flowBody, err := io.ReadAll(flowResp.Body)
	if err != nil {
		return "", fmt.Errorf("read login flow response: %w", err)
	}

	if flowResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("login flow returned status %d: %s", flowResp.StatusCode, string(flowBody))
	}

	var flow loginFlowResponse
	if err := json.Unmarshal(flowBody, &flow); err != nil {
		return "", fmt.Errorf("unmarshal login flow response: %w", err)
	}

	// 2. パスワード検証
	loginBody := loginPasswordRequest{
		Method:     "password",
		Identifier: email,
		Password:   password,
	}

	payload, err := json.Marshal(loginBody)
	if err != nil {
		return "", fmt.Errorf("marshal login request: %w", err)
	}

	loginURL := fmt.Sprintf("%s/self-service/login?flow=%s", c.publicURL, flow.ID)
	loginReq, err := http.NewRequestWithContext(ctx, http.MethodPost, loginURL, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("create login request: %w", err)
	}
	loginReq.Header.Set("Content-Type", "application/json")

	loginResp, err := c.httpClient.Do(loginReq)
	if err != nil {
		return "", fmt.Errorf("call kratos login API: %w", err)
	}
	defer loginResp.Body.Close()

	loginRespBody, err := io.ReadAll(loginResp.Body)
	if err != nil {
		return "", fmt.Errorf("read login response: %w", err)
	}

	// 400/401 は認証失敗
	if loginResp.StatusCode == http.StatusBadRequest || loginResp.StatusCode == http.StatusUnauthorized {
		return "", ErrInvalidCredentials
	}

	if loginResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("kratos login returned status %d: %s", loginResp.StatusCode, string(loginRespBody))
	}

	var result loginPasswordResponse
	if err := json.Unmarshal(loginRespBody, &result); err != nil {
		return "", fmt.Errorf("unmarshal login response: %w", err)
	}

	return result.Session.Identity.ID, nil
}
