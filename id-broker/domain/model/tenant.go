package model

// Tenant はテナントを表すエンティティ。
type Tenant struct {
	TenantID   string
	Name       string
	Domain     string
	AuthMethod string
	IdpConfig  *IdpConfig
}
