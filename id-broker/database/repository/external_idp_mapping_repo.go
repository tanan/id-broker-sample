package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/tanan/id-broker-sample/id-broker/database/model"
)

// ExternalIdpMappingRepository は外部 IdP マッピングの永続化操作を提供する。
type ExternalIdpMappingRepository interface {
	// Create は新しいマッピングを作成する。
	Create(ctx context.Context, mapping *model.ExternalIdpMapping) error
	// FindByProviderAndSub はプロバイダーと外部 sub からマッピングを検索する。
	FindByProviderAndSub(ctx context.Context, provider, externalSub string) (*model.ExternalIdpMapping, error)
}

type externalIdpMappingRepository struct {
	db *gorm.DB
}

// NewExternalIdpMappingRepository は新しい ExternalIdpMappingRepository を返す。
func NewExternalIdpMappingRepository(db *gorm.DB) ExternalIdpMappingRepository {
	return &externalIdpMappingRepository{db: db}
}

func (r *externalIdpMappingRepository) Create(ctx context.Context, mapping *model.ExternalIdpMapping) error {
	if err := r.db.WithContext(ctx).Create(mapping).Error; err != nil {
		return fmt.Errorf("create external idp mapping: %w", err)
	}
	return nil
}

func (r *externalIdpMappingRepository) FindByProviderAndSub(ctx context.Context, provider, externalSub string) (*model.ExternalIdpMapping, error) {
	var mapping model.ExternalIdpMapping
	if err := r.db.WithContext(ctx).Where("provider = ? AND external_sub = ?", provider, externalSub).First(&mapping).Error; err != nil {
		return nil, fmt.Errorf("find external idp mapping by provider %q sub %q: %w", provider, externalSub, err)
	}
	return &mapping, nil
}
