package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	dbmodel "github.com/tanan/id-broker-sample/id-broker/database/model"
	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
)

// UserRoleRepository はユーザーロールの永続化操作を提供する。
type UserRoleRepository interface {
	// Create は新しいロールを割り当てる。
	Create(ctx context.Context, role *domainmodel.UserRole) error
	// FindByUserID はユーザーの全ロールを取得する。
	FindByUserID(ctx context.Context, userID string) ([]domainmodel.UserRole, error)
}

type userRoleRepository struct {
	db *gorm.DB
}

// NewUserRoleRepository は新しい UserRoleRepository を返す。
func NewUserRoleRepository(db *gorm.DB) UserRoleRepository {
	return &userRoleRepository{db: db}
}

func (r *userRoleRepository) Create(ctx context.Context, role *domainmodel.UserRole) error {
	now := time.Now()
	row := &dbmodel.UserRole{
		UserID:    role.UserID,
		Role:      role.Role,
		CreatedAt: now,
	}
	if err := r.db.WithContext(ctx).Create(row).Error; err != nil {
		return fmt.Errorf("create user role: %w", err)
	}
	return nil
}

func (r *userRoleRepository) FindByUserID(ctx context.Context, userID string) ([]domainmodel.UserRole, error) {
	var rows []dbmodel.UserRole
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("find user roles by user_id %q: %w", userID, err)
	}
	result := make([]domainmodel.UserRole, len(rows))
	for i, row := range rows {
		result[i] = domainmodel.UserRole{
			UserID: row.UserID,
			Role:   row.Role,
		}
	}
	return result, nil
}
