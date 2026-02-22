package model

// HydraLoginRequest は Hydra のログインリクエスト情報を表す。
//
// Hydra Admin API から取得した login challenge の状態を保持する。
// Skip が true の場合、ユーザーは既に認証済みであり、
// 再度ログイン画面を表示する必要がない。
type HydraLoginRequest struct {
	Challenge string
	Subject   string
	Skip      bool
}
