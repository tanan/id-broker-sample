package repository

import "errors"

// ErrNotFound はレコードが見つからない場合に返すセンチネルエラー。
//
// Repository の Find 系メソッドで GORM の gorm.ErrRecordNotFound を
// 本エラーにラップ変換する。上位レイヤー (Service / Handler) は
// errors.Is(err, repository.ErrNotFound) で判定できるため、
// gorm への依存が不要になる。
var ErrNotFound = errors.New("record not found")
