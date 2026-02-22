package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/tanan/id-broker-sample/id-broker/database/repository"
	"github.com/tanan/id-broker-sample/id-broker/database/uow"
	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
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

// HandleExternalCallbackInput は HandleExternalCallback メソッドの入力パラメータ。
type HandleExternalCallbackInput struct {
	Code  string
	State string
}

// HandleExternalCallbackOutput は HandleExternalCallback メソッドの出力。
type HandleExternalCallbackOutput struct {
	RedirectURL string
}

// AuthService は認証関連のビジネスロジックを提供する。
type AuthService struct {
	uow          uow.UnitOfWork
	kratosClient kratos.KratosClient
	hydraClient  hydra.HydraClient
	stateEncoder *StateEncoder
	httpClient   *http.Client
}

// NewAuthService は新しい AuthService を返す。
//
// Example:
//
//	enc := service.NewStateEncoder("secret")
//	svc := service.NewAuthService(unitOfWork, kratosClient, hydraClient, enc)
//	out, err := svc.DetermineAuthMethod(ctx, service.DetermineAuthMethodInput{
//	    Email:          "user@example.com",
//	    LoginChallenge: "challenge123",
//	})
func NewAuthService(uow uow.UnitOfWork, kratosClient kratos.KratosClient, hydraClient hydra.HydraClient, stateEncoder *StateEncoder) *AuthService {
	return &AuthService{
		uow:          uow,
		kratosClient: kratosClient,
		hydraClient:  hydraClient,
		stateEncoder: stateEncoder,
		httpClient:   &http.Client{},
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

	// 5. external 認証: IdpConfig + state からリダイレクト URL を構築
	if tenant.IdpConfig == nil {
		return nil, fmt.Errorf("tenant %q has external auth but no idp_config", tenant.TenantID)
	}

	redirectURL, err := s.buildExternalRedirectURL(tenant.IdpConfig, input.LoginChallenge, domain)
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

// buildExternalRedirectURL は state パラメータ付きの OAuth2 認可エンドポイント URL を構築する。
func (s *AuthService) buildExternalRedirectURL(cfg *domainmodel.IdpConfig, loginChallenge, tenantDomain string) (string, error) {
	state, err := s.stateEncoder.Encode(CallbackState{
		LoginChallenge: loginChallenge,
		TenantDomain:   tenantDomain,
		Provider:       "external",
	})
	if err != nil {
		return "", fmt.Errorf("encode state: %w", err)
	}

	u, err := url.Parse(cfg.AuthURL)
	if err != nil {
		return "", fmt.Errorf("parse auth_url: %w", err)
	}

	q := u.Query()
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", cfg.RedirectURL)
	q.Set("response_type", "code")
	q.Set("scope", strings.Join(cfg.Scopes, " "))
	q.Set("state", state)
	u.RawQuery = q.Encode()

	return u.String(), nil
}

// HandleExternalCallback は External IdP からのコールバックを処理する。
//
// フロー:
//  1. state をデコードし login_challenge, tenant_domain, provider を復元
//  2. テナントの idp_config を取得
//  3. code → token 交換 → id_token から sub, email を抽出
//  4. external_idp_mapping を検索
//     - 存在: 既存ユーザーの user_id を取得
//     - 不在: invited ユーザーを検索し、マッピング作成 + active 更新
//  5. Hydra login accept → redirect URL
//
// Parameters:
//   - ctx: Context for cancellation and deadlines
//   - input: code と state (HMAC 署名付き)
//
// Returns:
//   - *HandleExternalCallbackOutput: Hydra リダイレクト URL
//   - error: state 不正 (ErrUnauthorized)、ユーザー未検出 (ErrNotFound)、その他エラー
func (s *AuthService) HandleExternalCallback(ctx context.Context, input HandleExternalCallbackInput) (*HandleExternalCallbackOutput, error) {
	// 1. State デコード・検証
	cbState, err := s.stateEncoder.Decode(input.State)
	if err != nil {
		return nil, fmt.Errorf("decode state: %w: %w", err, ErrUnauthorized)
	}

	// 2. テナント IdP 設定取得
	repos := s.uow.NewRepositoryManager()
	tenant, err := repos.TenantRepo().FindByEmailDomain(ctx, cbState.TenantDomain)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("tenant for domain %q: %w", cbState.TenantDomain, ErrNotFound)
		}
		return nil, fmt.Errorf("find tenant: %w", err)
	}
	if tenant.IdpConfig == nil {
		return nil, fmt.Errorf("idp_config is nil for tenant %s", tenant.TenantID)
	}

	// 3. Token 交換 + ユーザー情報抽出
	tokenResp, err := ExchangeCodeForToken(ctx, s.httpClient, tenant.IdpConfig, input.Code)
	if err != nil {
		return nil, fmt.Errorf("exchange code: %w", err)
	}

	userInfo, err := ParseIDToken(tokenResp.IDToken)
	if err != nil {
		return nil, fmt.Errorf("parse id_token: %w", err)
	}

	// 4. マッピング検索
	var userID string
	mapping, err := repos.ExternalIdpMappingRepo().FindByProviderAndSub(ctx, cbState.Provider, userInfo.Sub)
	if err != nil {
		if !errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("find external mapping: %w", err)
		}

		// マッピングが存在しない → 初回ログイン: invited ユーザーを検索
		user, findErr := repos.UserRepo().FindByEmailAndTenant(ctx, userInfo.Email, tenant.TenantID)
		if findErr != nil {
			if errors.Is(findErr, repository.ErrNotFound) {
				return nil, fmt.Errorf("invited user %q in tenant %q: %w", userInfo.Email, tenant.TenantID, ErrNotFound)
			}
			return nil, fmt.Errorf("find invited user: %w", findErr)
		}

		// トランザクション内でマッピング作成 + ステータス更新
		txErr := s.uow.Do(ctx, func(ctx context.Context, txRepos uow.RepositoryManager) error {
			if err := txRepos.ExternalIdpMappingRepo().Create(ctx, &domainmodel.ExternalIdpMapping{
				UserID:      user.UserID,
				Provider:    cbState.Provider,
				ExternalSub: userInfo.Sub,
			}); err != nil {
				return fmt.Errorf("create external mapping: %w", err)
			}

			if user.Status == UserStatusInvited {
				if err := txRepos.UserRepo().UpdateStatus(ctx, user.UserID, UserStatusActive); err != nil {
					return fmt.Errorf("activate user: %w", err)
				}
			}
			return nil
		})
		if txErr != nil {
			return nil, txErr
		}

		userID = user.UserID
	} else {
		userID = mapping.UserID
	}

	// 5. Hydra Login Accept
	redirectURL, err := s.hydraClient.AcceptLoginRequest(ctx, cbState.LoginChallenge, userID)
	if err != nil {
		return nil, fmt.Errorf("accept login request: %w", err)
	}

	return &HandleExternalCallbackOutput{
		RedirectURL: redirectURL,
	}, nil
}
