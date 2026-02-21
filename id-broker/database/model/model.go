package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// UserStatus はユーザーの状態を表す。
type UserStatus = string

const (
	UserStatusInvited UserStatus = "invited"
	UserStatusActive  UserStatus = "active"
)

// IdpConfig は外部 IdP の設定を表す (JSONB)。
type IdpConfig struct {
	Provider     string   `json:"provider"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	AuthURL      string   `json:"auth_url"`
	TokenURL     string   `json:"token_url"`
	RedirectURL  string   `json:"redirect_url"`
	Scopes       []string `json:"scopes"`
}

// Value は database/sql/driver.Valuer を実装し、JSONB として DB に書き込む。
func (c IdpConfig) Value() (driver.Value, error) {
	return json.Marshal(c)
}

// Scan は database/sql.Scanner を実装し、JSONB から読み取る。
func (c *IdpConfig) Scan(src any) error {
	if src == nil {
		return nil
	}
	b, ok := src.([]byte)
	if !ok {
		return fmt.Errorf("IdpConfig.Scan: unexpected type %T", src)
	}
	return json.Unmarshal(b, c)
}
