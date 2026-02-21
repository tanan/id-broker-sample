package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/tanan/id-broker-sample/id-broker/database/model"
)

// UserRoleRepository はユーザーロールの永続化操作を提供する。
type UserRoleRepository struct {
	db *gorm.DB
}

// NewUserRoleRepository は新しい UserRoleRepository を返す。
func NewUserRoleRepository(db *gorm.DB) *UserRoleRepository {
	return &UserRoleRepository{db: db}
}

// Create は新しいロールを割り当てる。
func (r *UserRoleRepository) Create(ctx context.Context, role *model.UserRole) error {
	if err := r.db.WithContext(ctx).Create(role).Error; err != nil {
		return fmt.Errorf("create user role: %w", err)
	}
	return nil
}

// FindByUserID はユーザーの全ロールを取得する。
func (r *UserRoleRepository) FindByUserID(ctx context.Context, userID string) ([]model.UserRole, error) {
	var roles []model.UserRole
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).Find(&roles).Error; err != nil {
		return nil, fmt.Errorf("find user roles by user_id %q: %w", userID, err)
	}
	return roles, nil
}
