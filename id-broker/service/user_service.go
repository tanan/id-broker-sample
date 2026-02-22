package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/tanan/id-broker-sample/id-broker/database/repository"
	"github.com/tanan/id-broker-sample/id-broker/database/uow"
	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
	"github.com/tanan/id-broker-sample/id-broker/kratos"
	"github.com/tanan/id-broker-sample/id-broker/util"
)

// ErrNotFound は対象リソースが見つからない場合に返すドメインエラー。
//
// Handler 層では errors.Is(err, service.ErrNotFound) で判定し、
// gorm への依存を排除する。
var ErrNotFound = errors.New("not found")

// UserStatus はユーザーの状態を表す。
type UserStatus = string

const (
	UserStatusInvited UserStatus = "invited"
	UserStatusActive  UserStatus = "active"
)

// InviteUserInput は InviteUser メソッドの入力パラメータ。
type InviteUserInput struct {
	Email string
	Role  string
}

// InviteUserOutput は InviteUser メソッドの出力。
type InviteUserOutput struct {
	UserID   string
	Email    string
	TenantID string
	Status   string
}

// UserService はユーザー関連のビジネスロジックを提供する。
type UserService struct {
	uow          uow.UnitOfWork
	kratosClient kratos.KratosClient
}

// NewUserService は新しい UserService を返す。
//
// Example:
//
//	svc := service.NewUserService(unitOfWork, kratosClient)
//	out, err := svc.InviteUser(ctx, service.InviteUserInput{
//	    Email: "user@example.com",
//	    Role:  "member",
//	})
func NewUserService(uow uow.UnitOfWork, kratosClient kratos.KratosClient) *UserService {
	return &UserService{
		uow:          uow,
		kratosClient: kratosClient,
	}
}

// InviteUser は新しいユーザーを招待する。
//
// フロー:
//  1. email ドメインからテナントを検索
//  2. ULID でユーザー ID を生成
//  3. Kratos に Identity を作成
//  4. DB トランザクション内で users, kratos_user_mapping, user_roles を INSERT
//
// Parameters:
//   - ctx: Context for cancellation and deadlines
//   - input: 招待に必要な email と role
//
// Returns:
//   - *InviteUserOutput: 作成されたユーザー情報
//   - error: テナント未検出 (ErrNotFound をラップ)、Kratos 失敗、DB エラー
func (s *UserService) InviteUser(ctx context.Context, input InviteUserInput) (*InviteUserOutput, error) {
	// 1. email ドメインからテナントを検索 (トランザクション外)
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

	// 2. ULID でユーザー ID を生成
	userID := util.NewULID()

	// 3. Kratos に Identity を作成
	kratosUserID, err := s.kratosClient.CreateIdentity(ctx, input.Email, tenant.TenantID, userID)
	if err != nil {
		return nil, fmt.Errorf("create kratos identity: %w", err)
	}

	// 4. DB トランザクション内で 3 テーブルに INSERT
	err = s.uow.Do(ctx, func(ctx context.Context, repos uow.RepositoryManager) error {
		if err := repos.UserRepo().Create(ctx, &domainmodel.User{
			UserID:   userID,
			TenantID: tenant.TenantID,
			Email:    input.Email,
			Status:   UserStatusInvited,
		}); err != nil {
			return err
		}

		if err := repos.KratosUserMappingRepo().Create(ctx, &domainmodel.KratosUserMapping{
			UserID:       userID,
			KratosUserID: kratosUserID,
		}); err != nil {
			return err
		}

		if err := repos.UserRoleRepo().Create(ctx, &domainmodel.UserRole{
			UserID: userID,
			Role:   input.Role,
		}); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("insert user records: %w", err)
	}

	return &InviteUserOutput{
		UserID:   userID,
		Email:    input.Email,
		TenantID: tenant.TenantID,
		Status:   UserStatusInvited,
	}, nil
}

// extractEmailDomain は email アドレスからドメイン部分を抽出する。
//
// Example:
//
//	extractEmailDomain("user@example.com") // "example.com"
//	extractEmailDomain("invalid")          // ""
func extractEmailDomain(email string) string {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 || parts[1] == "" {
		return ""
	}
	return parts[1]
}
