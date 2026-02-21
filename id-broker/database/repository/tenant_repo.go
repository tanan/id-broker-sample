package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/tanan/id-broker-sample/id-broker/database/model"
)

// TenantRepository はテナントの永続化操作を提供する。
type TenantRepository struct {
	db *gorm.DB
}

// NewTenantRepository は新しい TenantRepository を返す。
func NewTenantRepository(db *gorm.DB) *TenantRepository {
	return &TenantRepository{db: db}
}

// FindByDomain は email ドメインからテナントを検索する。
//
// Example:
//
//	repo := repository.NewTenantRepository(db)
//	tenant, err := repo.FindByDomain(ctx, "example.com")
func (r *TenantRepository) FindByDomain(ctx context.Context, domain string) (*model.Tenant, error) {
	var tenant model.Tenant
	if err := r.db.WithContext(ctx).Where("domain = ?", domain).First(&tenant).Error; err != nil {
		return nil, fmt.Errorf("find tenant by domain %q: %w", domain, err)
	}
	return &tenant, nil
}
