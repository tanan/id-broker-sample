package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	dbmodel "github.com/tanan/id-broker-sample/id-broker/database/model"
	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
)

// UserRepository はユーザーの永続化操作を提供する。
type UserRepository interface {
	// Create は新しいユーザーを作成する。
	Create(ctx context.Context, user *domainmodel.User) error
	// FindByID はユーザー ID でユーザーを取得する。
	FindByID(ctx context.Context, userID string) (*domainmodel.User, error)
	// FindByEmailAndTenant はテナント内で email からユーザーを検索する。
	FindByEmailAndTenant(ctx context.Context, email, tenantID string) (*domainmodel.User, error)
	// UpdateStatus はユーザーのステータスを更新する。
	UpdateStatus(ctx context.Context, userID string, status string) error
}

type userRepository struct {
	db *gorm.DB
}

// NewUserRepository は新しい UserRepository を返す。
func NewUserRepository(db *gorm.DB) UserRepository {
	return &userRepository{db: db}
}

func (r *userRepository) Create(ctx context.Context, user *domainmodel.User) error {
	now := time.Now()
	row := &dbmodel.User{
		UserID:    user.UserID,
		TenantID:  user.TenantID,
		Email:     user.Email,
		Status:    user.Status,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := r.db.WithContext(ctx).Create(row).Error; err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

func (r *userRepository) FindByID(ctx context.Context, userID string) (*domainmodel.User, error) {
	var row dbmodel.User
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("find user by id %q: %w", userID, ErrNotFound)
		}
		return nil, fmt.Errorf("find user by id %q: %w", userID, err)
	}
	return &domainmodel.User{
		UserID:   row.UserID,
		TenantID: row.TenantID,
		Email:    row.Email,
		Status:   row.Status,
	}, nil
}

func (r *userRepository) FindByEmailAndTenant(ctx context.Context, email, tenantID string) (*domainmodel.User, error) {
	var row dbmodel.User
	if err := r.db.WithContext(ctx).Where("email = ? AND tenant_id = ?", email, tenantID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("find user by email %q in tenant %q: %w", email, tenantID, ErrNotFound)
		}
		return nil, fmt.Errorf("find user by email %q in tenant %q: %w", email, tenantID, err)
	}
	return &domainmodel.User{
		UserID:   row.UserID,
		TenantID: row.TenantID,
		Email:    row.Email,
		Status:   row.Status,
	}, nil
}

func (r *userRepository) UpdateStatus(ctx context.Context, userID string, status string) error {
	result := r.db.WithContext(ctx).
		Model(&dbmodel.User{}).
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
