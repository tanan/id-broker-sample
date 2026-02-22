package model

// ExternalIdpMapping は外部 IdP とユーザーの対応関係を表す値オブジェクト。
type ExternalIdpMapping struct {
	UserID      string
	Provider    string
	ExternalSub string
}
