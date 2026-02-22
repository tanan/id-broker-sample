package model

// User はユーザーの集約ルート。
type User struct {
	UserID   string
	TenantID string
	Email    string
	Status   string
}
