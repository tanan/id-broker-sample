package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/tanan/id-broker-sample/id-broker/database/model"
)

// TenantRepository はテナントの永続化操作を提供する。
type TenantRepository interface {
	// FindByDomain は email ドメインからテナントを検索する。
	FindByDomain(ctx context.Context, domain string) (*model.Tenant, error)
}

type tenantRepository struct {
	db *gorm.DB
}

// NewTenantRepository は新しい TenantRepository を返す。
func NewTenantRepository(db *gorm.DB) TenantRepository {
	return &tenantRepository{db: db}
}

func (r *tenantRepository) FindByDomain(ctx context.Context, domain string) (*model.Tenant, error) {
	var tenant model.Tenant
	if err := r.db.WithContext(ctx).Where("domain = ?", domain).First(&tenant).Error; err != nil {
		return nil, fmt.Errorf("find tenant by domain %q: %w", domain, err)
	}
	return &tenant, nil
}
