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

// KratosUserMappingRepository は Kratos Identity マッピングの永続化操作を提供する。
type KratosUserMappingRepository interface {
	// Create は新しいマッピングを作成する。
	Create(ctx context.Context, mapping *domainmodel.KratosUserMapping) error
	// FindByKratosUserID は Kratos ユーザー ID からマッピングを検索する。
	FindByKratosUserID(ctx context.Context, kratosUserID string) (*domainmodel.KratosUserMapping, error)
}

type kratosUserMappingRepository struct {
	db *gorm.DB
}

// NewKratosUserMappingRepository は新しい KratosUserMappingRepository を返す。
func NewKratosUserMappingRepository(db *gorm.DB) KratosUserMappingRepository {
	return &kratosUserMappingRepository{db: db}
}

func (r *kratosUserMappingRepository) Create(ctx context.Context, mapping *domainmodel.KratosUserMapping) error {
	now := time.Now()
	row := &dbmodel.KratosUserMapping{
		UserID:       mapping.UserID,
		KratosUserID: mapping.KratosUserID,
		CreatedAt:    now,
	}
	if err := r.db.WithContext(ctx).Create(row).Error; err != nil {
		return fmt.Errorf("create kratos user mapping: %w", err)
	}
	return nil
}

func (r *kratosUserMappingRepository) FindByKratosUserID(ctx context.Context, kratosUserID string) (*domainmodel.KratosUserMapping, error) {
	var row dbmodel.KratosUserMapping
	if err := r.db.WithContext(ctx).Where("kratos_user_id = ?", kratosUserID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("find kratos mapping by kratos_user_id %q: %w", kratosUserID, ErrNotFound)
		}
		return nil, fmt.Errorf("find kratos mapping by kratos_user_id %q: %w", kratosUserID, err)
	}
	return &domainmodel.KratosUserMapping{
		UserID:       row.UserID,
		KratosUserID: row.KratosUserID,
	}, nil
}
