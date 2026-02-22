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

// ExternalIdpMappingRepository は外部 IdP マッピングの永続化操作を提供する。
type ExternalIdpMappingRepository interface {
	// Create は新しいマッピングを作成する。
	Create(ctx context.Context, mapping *domainmodel.ExternalIdpMapping) error
	// FindByProviderAndSub はプロバイダーと外部 sub からマッピングを検索する。
	FindByProviderAndSub(ctx context.Context, provider, externalSub string) (*domainmodel.ExternalIdpMapping, error)
}

type externalIdpMappingRepository struct {
	db *gorm.DB
}

// NewExternalIdpMappingRepository は新しい ExternalIdpMappingRepository を返す。
func NewExternalIdpMappingRepository(db *gorm.DB) ExternalIdpMappingRepository {
	return &externalIdpMappingRepository{db: db}
}

func (r *externalIdpMappingRepository) Create(ctx context.Context, mapping *domainmodel.ExternalIdpMapping) error {
	now := time.Now()
	row := &dbmodel.ExternalIdpMapping{
		UserID:      mapping.UserID,
		Provider:    mapping.Provider,
		ExternalSub: mapping.ExternalSub,
		CreatedAt:   now,
	}
	if err := r.db.WithContext(ctx).Create(row).Error; err != nil {
		return fmt.Errorf("create external idp mapping: %w", err)
	}
	return nil
}

func (r *externalIdpMappingRepository) FindByProviderAndSub(ctx context.Context, provider, externalSub string) (*domainmodel.ExternalIdpMapping, error) {
	var row dbmodel.ExternalIdpMapping
	if err := r.db.WithContext(ctx).Where("provider = ? AND external_sub = ?", provider, externalSub).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("find external idp mapping by provider %q sub %q: %w", provider, externalSub, ErrNotFound)
		}
		return nil, fmt.Errorf("find external idp mapping by provider %q sub %q: %w", provider, externalSub, err)
	}
	return &domainmodel.ExternalIdpMapping{
		UserID:      row.UserID,
		Provider:    row.Provider,
		ExternalSub: row.ExternalSub,
	}, nil
}
