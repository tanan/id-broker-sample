package repository

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	dbmodel "github.com/tanan/id-broker-sample/id-broker/database/model"
	domainmodel "github.com/tanan/id-broker-sample/id-broker/domain/model"
)

// TenantRepository はテナントの永続化操作を提供する。
type TenantRepository interface {
	// FindByEmailDomain は email ドメインからテナントを検索する。
	FindByEmailDomain(ctx context.Context, domain string) (*domainmodel.Tenant, error)
}

type tenantRepository struct {
	db *gorm.DB
}

// NewTenantRepository は新しい TenantRepository を返す。
func NewTenantRepository(db *gorm.DB) TenantRepository {
	return &tenantRepository{db: db}
}

func (r *tenantRepository) FindByEmailDomain(ctx context.Context, domain string) (*domainmodel.Tenant, error) {
	var row dbmodel.Tenant
	if err := r.db.WithContext(ctx).Where("domain = ?", domain).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("find tenant by domain %q: %w", domain, ErrNotFound)
		}
		return nil, fmt.Errorf("find tenant by domain %q: %w", domain, err)
	}

	var idpCfg *domainmodel.IdpConfig
	if row.IdpConfig != nil {
		parsed, err := domainmodel.ParseIdpConfig(*row.IdpConfig)
		if err != nil {
			return nil, fmt.Errorf("parse idp_config: %w", err)
		}
		idpCfg = parsed
	}

	return &domainmodel.Tenant{
		TenantID:   row.TenantID,
		Name:       row.Name,
		Domain:     row.Domain,
		AuthMethod: row.AuthMethod,
		IdpConfig:  idpCfg,
	}, nil
}
