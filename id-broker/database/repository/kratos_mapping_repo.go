package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/tanan/id-broker-sample/id-broker/database/model"
)

// KratosUserMappingRepository は Kratos Identity マッピングの永続化操作を提供する。
type KratosUserMappingRepository interface {
	// Create は新しいマッピングを作成する。
	Create(ctx context.Context, mapping *model.KratosUserMapping) error
	// FindByKratosUserID は Kratos ユーザー ID からマッピングを検索する。
	FindByKratosUserID(ctx context.Context, kratosUserID string) (*model.KratosUserMapping, error)
}

type kratosUserMappingRepository struct {
	db *gorm.DB
}

// NewKratosUserMappingRepository は新しい KratosUserMappingRepository を返す。
func NewKratosUserMappingRepository(db *gorm.DB) KratosUserMappingRepository {
	return &kratosUserMappingRepository{db: db}
}

func (r *kratosUserMappingRepository) Create(ctx context.Context, mapping *model.KratosUserMapping) error {
	if err := r.db.WithContext(ctx).Create(mapping).Error; err != nil {
		return fmt.Errorf("create kratos user mapping: %w", err)
	}
	return nil
}

func (r *kratosUserMappingRepository) FindByKratosUserID(ctx context.Context, kratosUserID string) (*model.KratosUserMapping, error) {
	var mapping model.KratosUserMapping
	if err := r.db.WithContext(ctx).Where("kratos_user_id = ?", kratosUserID).First(&mapping).Error; err != nil {
		return nil, fmt.Errorf("find kratos mapping by kratos_user_id %q: %w", kratosUserID, err)
	}
	return &mapping, nil
}
