package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/tanan/id-broker-sample/id-broker/database/repository"
	"github.com/tanan/id-broker-sample/id-broker/database/uow"
	"github.com/tanan/id-broker-sample/id-broker/hydra"
)

// HandleConsentInput は HandleConsent メソッドの入力パラメータ。
type HandleConsentInput struct {
	ConsentChallenge string
}

// HandleConsentOutput は HandleConsent メソッドの出力。
type HandleConsentOutput struct {
	RedirectURL string
}

// ConsentService は Consent フローのビジネスロジックを提供する。
type ConsentService struct {
	uow         uow.UnitOfWork
	hydraClient hydra.HydraClient
}

// NewConsentService は新しい ConsentService を返す。
//
// Example:
//
//	svc := service.NewConsentService(unitOfWork, hydraClient)
//	out, err := svc.HandleConsent(ctx, service.HandleConsentInput{
//	    ConsentChallenge: "consent_challenge_123",
//	})
func NewConsentService(uow uow.UnitOfWork, hydraClient hydra.HydraClient) *ConsentService {
	return &ConsentService{
		uow:         uow,
		hydraClient: hydraClient,
	}
}

// HandleConsent は Hydra の consent フローを処理する。
//
// フロー:
//  1. Hydra から consent request 情報を取得 (subject = user_id)
//  2. subject (user_id) から User 情報を取得
//  3. user_id から roles を取得
//  4. カスタムクレーム (tenant_id, roles, email) を構築し Hydra consent accept を実行
//
// Parameters:
//   - ctx: Context for cancellation and deadlines
//   - input: consent_challenge
//
// Returns:
//   - *HandleConsentOutput: Hydra リダイレクト URL
//   - error: ユーザー未検出 (ErrNotFound)、Hydra エラー等
func (s *ConsentService) HandleConsent(ctx context.Context, input HandleConsentInput) (*HandleConsentOutput, error) {
	// 1. Consent Request 取得
	consentReq, err := s.hydraClient.GetConsentRequest(ctx, input.ConsentChallenge)
	if err != nil {
		return nil, fmt.Errorf("get consent request: %w", err)
	}

	// 2. User 情報取得 (subject = user_id)
	repos := s.uow.NewRepositoryManager()
	user, err := repos.UserRepo().FindByID(ctx, consentReq.Subject)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("user %q: %w", consentReq.Subject, ErrNotFound)
		}
		return nil, fmt.Errorf("find user: %w", err)
	}

	// 3. Roles 取得
	userRoles, err := repos.UserRoleRepo().FindByUserID(ctx, user.UserID)
	if err != nil {
		return nil, fmt.Errorf("find user roles: %w", err)
	}

	roles := make([]string, len(userRoles))
	for i, r := range userRoles {
		roles[i] = r.Role
	}

	// 4. カスタムクレームを構築して consent accept
	claims := map[string]any{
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
