package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/tanan/id-broker-sample/id-broker/database/model"
)

// UserRepository はユーザーの永続化操作を提供する。
type UserRepository struct {
	db *gorm.DB
}

// NewUserRepository は新しい UserRepository を返す。
func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

// Create は新しいユーザーを作成する。
func (r *UserRepository) Create(ctx context.Context, user *model.User) error {
	if err := r.db.WithContext(ctx).Create(user).Error; err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

// FindByID はユーザー ID でユーザーを取得する。
func (r *UserRepository) FindByID(ctx context.Context, userID string) (*model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&user).Error; err != nil {
		return nil, fmt.Errorf("find user by id %q: %w", userID, err)
	}
	return &user, nil
}

// FindByEmailAndTenant はテナント内で email からユーザーを検索する。
func (r *UserRepository) FindByEmailAndTenant(ctx context.Context, email, tenantID string) (*model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).Where("email = ? AND tenant_id = ?", email, tenantID).First(&user).Error; err != nil {
		return nil, fmt.Errorf("find user by email %q in tenant %q: %w", email, tenantID, err)
	}
	return &user, nil
}

// UpdateStatus はユーザーのステータスを更新する。
func (r *UserRepository) UpdateStatus(ctx context.Context, userID string, status model.UserStatus) error {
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
