package model

import (
	"encoding/json"
	"fmt"
)

// IdpConfig は外部 IdP の接続設定を表す。
//
// テナントの idp_config カラム (JSONB) からパースされる。
// auth_method が "external" のテナントで使用される。
type IdpConfig struct {
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	AuthURL      string   `json:"auth_url"`
	TokenURL     string   `json:"token_url"`
	RedirectURL  string   `json:"redirect_url"`
	Scopes       []string `json:"scopes"`
}

// ParseIdpConfig は JSONB 文字列を IdpConfig に変換する。
//
// Example:
//
//	cfg, err := model.ParseIdpConfig(`{"client_id":"xxx","auth_url":"https://..."}`)
//	if err != nil {
//	    return fmt.Errorf("parse idp_config: %w", err)
//	}
//
// Parameters:
//   - raw: JSON 文字列 (DB の idp_config カラム値)
//
// Returns:
//   - *IdpConfig: パース結果
//   - error: JSON パースに失敗した場合
func ParseIdpConfig(raw string) (*IdpConfig, error) {
	var cfg IdpConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, fmt.Errorf("unmarshal idp_config: %w", err)
	}
	return &cfg, nil
}
