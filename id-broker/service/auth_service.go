package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/tanan/id-broker-sample/id-broker/database/repository"
	"github.com/tanan/id-broker-sample/id-broker/database/uow"
	"github.com/tanan/id-broker-sample/id-broker/hydra"
	"github.com/tanan/id-broker-sample/id-broker/kratos"
)

// ErrUnauthorized は認証に失敗した場合に返すドメインエラー。
var ErrUnauthorized = errors.New("unauthorized")

// AuthMethod はテナントの認証方式を表す。
const (
	AuthMethodInternal = "internal"
	AuthMethodExternal = "external"
)

// DetermineAuthMethodInput は DetermineAuthMethod メソッドの入力パラメータ。
type DetermineAuthMethodInput struct {
	Email          string
	LoginChallenge string
}

// DetermineAuthMethodOutput は DetermineAuthMethod メソッドの出力。
type DetermineAuthMethodOutput struct {
	AuthMethod     string
	RedirectURL    string
	LoginChallenge string
}

// PasswordLoginInput は PasswordLogin メソッドの入力パラメータ。
type PasswordLoginInput struct {
	Email          string
	Password       string
	LoginChallenge string
}

// PasswordLoginOutput は PasswordLogin メソッドの出力。
type PasswordLoginOutput struct {
	RedirectURL string
}

// AuthService は認証関連のビジネスロジックを提供する。
type AuthService struct {
	uow          uow.UnitOfWork
	kratosClient kratos.KratosClient
	hydraClient  hydra.HydraClient
}

// NewAuthService は新しい AuthService を返す。
//
// Example:
//
//	svc := service.NewAuthService(unitOfWork, kratosClient, hydraClient)
//	out, err := svc.DetermineAuthMethod(ctx, service.DetermineAuthMethodInput{
//	    Email:          "user@example.com",
//	    LoginChallenge: "challenge123",
//	})
func NewAuthService(uow uow.UnitOfWork, kratosClient kratos.KratosClient, hydraClient hydra.HydraClient) *AuthService {
	return &AuthService{
		uow:          uow,
		kratosClient: kratosClient,
		hydraClient:  hydraClient,
	}
}

// DetermineAuthMethod はメールアドレスから認証方式を判定する。
//
// フロー:
//  1. Hydra GetLoginRequest で skip チェック
//  2. skip=true → AcceptLoginRequest して redirect_url を返却
//  3. email ドメインからテナント検索
//  4. auth_method == "internal" → {auth_method, login_challenge} を返却
//  5. auth_method == "external" → IdpConfig から外部 IdP リダイレクト URL を構築して返却
//
// Parameters:
//   - ctx: Context for cancellation and deadlines
//   - input: email と login_challenge
//
// Returns:
//   - *DetermineAuthMethodOutput: 認証方式とリダイレクト情報
//   - error: テナント未検出 (ErrNotFound)、Hydra/その他エラー
func (s *AuthService) DetermineAuthMethod(ctx context.Context, input DetermineAuthMethodInput) (*DetermineAuthMethodOutput, error) {
	// 1. Hydra で login challenge の状態を取得
	loginReq, err := s.hydraClient.GetLoginRequest(ctx, input.LoginChallenge)
	if err != nil {
		return nil, fmt.Errorf("get hydra login request: %w", err)
	}

	// 2. skip=true の場合、既に認証済みなのでそのまま accept
	if loginReq.Skip {
		redirectURL, err := s.hydraClient.AcceptLoginRequest(ctx, input.LoginChallenge, loginReq.Subject)
		if err != nil {
			return nil, fmt.Errorf("accept skipped login: %w", err)
		}
		return &DetermineAuthMethodOutput{
			RedirectURL: redirectURL,
		}, nil
	}

	// 3. email ドメインからテナント検索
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

	// 4. internal 認証
	if tenant.AuthMethod == AuthMethodInternal {
		return &DetermineAuthMethodOutput{
			AuthMethod:     AuthMethodInternal,
			LoginChallenge: input.LoginChallenge,
		}, nil
	}

	// 5. external 認証: IdpConfig からリダイレクト URL を構築
	if tenant.IdpConfig == nil {
		return nil, fmt.Errorf("tenant %q has external auth but no idp_config", tenant.TenantID)
	}

	redirectURL, err := buildExternalRedirectURL(tenant.IdpConfig.AuthURL, tenant.IdpConfig.ClientID, tenant.IdpConfig.RedirectURL, tenant.IdpConfig.Scopes)
	if err != nil {
		return nil, fmt.Errorf("build external redirect URL: %w", err)
	}

	return &DetermineAuthMethodOutput{
		AuthMethod:  AuthMethodExternal,
		RedirectURL: redirectURL,
	}, nil
}

// PasswordLogin は Kratos によるパスワード認証を行う。
//
// フロー:
//  1. kratosClient.VerifyPassword で email/password を検証 → kratosUserID
//  2. KratosUserMappingRepo.FindByKratosUserID → userID
//  3. UserRepo.FindByID → user
//  4. status == "invited" → UserRepo.UpdateStatus(userID, "active")
//  5. hydraClient.AcceptLoginRequest → redirectURL
//
// Parameters:
//   - ctx: Context for cancellation and deadlines
//   - input: email, password, login_challenge
//
// Returns:
//   - *PasswordLoginOutput: Hydra リダイレクト URL
//   - error: 認証失敗 (ErrUnauthorized)、ユーザー未検出 (ErrNotFound)、その他エラー
func (s *AuthService) PasswordLogin(ctx context.Context, input PasswordLoginInput) (*PasswordLoginOutput, error) {
	// 1. Kratos でパスワード検証
	kratosUserID, err := s.kratosClient.VerifyPassword(ctx, input.Email, input.Password)
	if err != nil {
		if errors.Is(err, kratos.ErrInvalidCredentials) {
			return nil, ErrUnauthorized
		}
		return nil, fmt.Errorf("verify password: %w", err)
	}

	// 2. Kratos user ID → app user ID
	repos := s.uow.NewRepositoryManager()
	mapping, err := repos.KratosUserMappingRepo().FindByKratosUserID(ctx, kratosUserID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("kratos mapping for %q: %w", kratosUserID, ErrNotFound)
		}
		return nil, fmt.Errorf("find kratos mapping: %w", err)
	}

	// 3. ユーザー取得
	user, err := repos.UserRepo().FindByID(ctx, mapping.UserID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("user %q: %w", mapping.UserID, ErrNotFound)
		}
		return nil, fmt.Errorf("find user: %w", err)
	}

	// 4. invited → active に遷移
	if user.Status == UserStatusInvited {
		if err := repos.UserRepo().UpdateStatus(ctx, user.UserID, UserStatusActive); err != nil {
			return nil, fmt.Errorf("activate user: %w", err)
		}
	}

	// 5. Hydra accept
	redirectURL, err := s.hydraClient.AcceptLoginRequest(ctx, input.LoginChallenge, user.UserID)
	if err != nil {
		return nil, fmt.Errorf("accept login request: %w", err)
	}

	return &PasswordLoginOutput{
		RedirectURL: redirectURL,
	}, nil
}

// buildExternalRedirectURL は OAuth2 認可エンドポイントの URL を構築する。
func buildExternalRedirectURL(authURL, clientID, redirectURL string, scopes []string) (string, error) {
	u, err := url.Parse(authURL)
	if err != nil {
		return "", fmt.Errorf("parse auth_url: %w", err)
	}

	q := u.Query()
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURL)
	q.Set("response_type", "code")
	q.Set("scope", strings.Join(scopes, " "))
	u.RawQuery = q.Encode()

	return u.String(), nil
}
