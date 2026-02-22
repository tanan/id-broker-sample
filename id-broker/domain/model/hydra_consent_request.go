package model

// HydraConsentRequest は Hydra の consent リクエスト情報を表す。
//
// Hydra Admin API GET /admin/oauth2/auth/requests/consent から取得した
// consent challenge の状態を保持する。Subject は login フローで認証された
// ユーザー ID (= app 側の user_id) に対応する。
type HydraConsentRequest struct {
	Challenge      string
	Subject        string
	RequestedScope []string
}
