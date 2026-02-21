package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/tanan/id-broker-sample/id-broker/database/model"
)

// UserStatus はユーザーの状態を表す。
type UserStatus = string

const (
	UserStatusInvited UserStatus = "invited"
	UserStatusActive  UserStatus = "active"
)

// UserRepository はユーザーの永続化操作を提供する。
type UserRepository interface {
	// Create は新しいユーザーを作成する。
	Create(ctx context.Context, user *model.User) error
	// FindByID はユーザー ID でユーザーを取得する。
	FindByID(ctx context.Context, userID string) (*model.User, error)
	// FindByEmailAndTenant はテナント内で email からユーザーを検索する。
	FindByEmailAndTenant(ctx context.Context, email, tenantID string) (*model.User, error)
	// UpdateStatus はユーザーのステータスを更新する。
	UpdateStatus(ctx context.Context, userID string, status UserStatus) error
}

type userRepository struct {
	db *gorm.DB
}

// NewUserRepository は新しい UserRepository を返す。
func NewUserRepository(db *gorm.DB) UserRepository {
	return &userRepository{db: db}
}

func (r *userRepository) Create(ctx context.Context, user *model.User) error {
	if err := r.db.WithContext(ctx).Create(user).Error; err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

func (r *userRepository) FindByID(ctx context.Context, userID string) (*model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&user).Error; err != nil {
		return nil, fmt.Errorf("find user by id %q: %w", userID, err)
	}
	return &user, nil
}

func (r *userRepository) FindByEmailAndTenant(ctx context.Context, email, tenantID string) (*model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).Where("email = ? AND tenant_id = ?", email, tenantID).First(&user).Error; err != nil {
		return nil, fmt.Errorf("find user by email %q in tenant %q: %w", email, tenantID, err)
	}
	return &user, nil
}

func (r *userRepository) UpdateStatus(ctx context.Context, userID string, status UserStatus) error {
	result := r.db.WithContext(ctx).
		Model(&model.User{}).
		Where("user_id = ?", userID).
		Updates(map[string]any{
			"status":     status,
			"updated_at": time.Now(),
		})
	if result.Error != nil {
		return fmt.Errorf("update user status: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("user not found: %s", userID)
	}
	return nil
}
