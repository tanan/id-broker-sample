package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// CallbackState はコールバック時に復元する情報を保持する。
//
// Phase 5 で外部 IdP にリダイレクトする際に state パラメータとして
// エンコードし、Phase 7 のコールバックでデコードして使用する。
type CallbackState struct {
	LoginChallenge string `json:"lc"`
	TenantDomain   string `json:"td"`
	Provider       string `json:"p"`
	ExpiresAt      int64  `json:"exp"`
}

// StateEncoder は state パラメータの HMAC 署名付きエンコード/デコードを行う。
type StateEncoder struct {
	secretKey []byte
}

// NewStateEncoder は新しい StateEncoder を返す。
//
// Example:
//
//	enc := service.NewStateEncoder("my-secret-key")
//	encoded, err := enc.Encode(service.CallbackState{...})
func NewStateEncoder(secretKey string) *StateEncoder {
	return &StateEncoder{secretKey: []byte(secretKey)}
}

// Encode は CallbackState を HMAC 署名付き文字列にエンコードする。
//
// 形式: base64(payload) + "." + base64(hmac-sha256)
// 有効期限は 10 分に設定される。
//
// Parameters:
//   - state: エンコードする状態情報
//
// Returns:
//   - string: エンコード済み state 文字列
//   - error: JSON マーシャルに失敗した場合
func (e *StateEncoder) Encode(state CallbackState) (string, error) {
	state.ExpiresAt = time.Now().Add(10 * time.Minute).Unix()

	payload, err := json.Marshal(state)
	if err != nil {
		return "", fmt.Errorf("marshal state: %w", err)
	}

	mac := hmac.New(sha256.New, e.secretKey)
	mac.Write(payload)
	sig := mac.Sum(nil)

	encoded := base64.URLEncoding.EncodeToString(payload) +
		"." + base64.URLEncoding.EncodeToString(sig)

	return encoded, nil
}

// Decode は state 文字列をデコード・署名検証・有効期限チェックする。
//
// Parameters:
//   - raw: エンコード済み state 文字列
//
// Returns:
//   - *CallbackState: デコード済み状態情報
//   - error: フォーマット不正、署名不一致、有効期限切れ
func (e *StateEncoder) Decode(raw string) (*CallbackState, error) {
	parts := strings.SplitN(raw, ".", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid state format")
	}

	payload, err := base64.URLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("decode payload: %w", err)
	}

	sig, err := base64.URLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode signature: %w", err)
	}

	mac := hmac.New(sha256.New, e.secretKey)
	mac.Write(payload)
	expectedSig := mac.Sum(nil)

	if !hmac.Equal(sig, expectedSig) {
		return nil, fmt.Errorf("invalid state signature")
	}

	var state CallbackState
	if err := json.Unmarshal(payload, &state); err != nil {
		return nil, fmt.Errorf("unmarshal state: %w", err)
	}

	if time.Now().Unix() > state.ExpiresAt {
		return nil, fmt.Errorf("state expired")
	}

	return &state, nil
}
