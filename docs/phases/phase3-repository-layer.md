# Phase 3: Repository 層 (GORM ベース)

## 概要

GORM を使った Repository 層を実装する。不要な抽象化を排除し、必要最小限の実装にする。

---

## ディレクトリ構成

```
id-broker/
  model/
    model.go                         # 5 GORM モデル + IdpConfig (JSONB)
  database/
    database.go                      # gorm.Open ラッパー
    repository/
      tenant_repo.go                 # FindByDomain
      user_repo.go                   # Create, FindByID, FindByEmailAndTenant, UpdateStatus
      kratos_mapping_repo.go         # Create, FindByKratosUserID
      external_idp_mapping_repo.go   # Create, FindByProviderAndSub
      user_role_repo.go              # Create, FindByUserID
```

---

## 設計方針

- **TxManager 不要**: GORM の `db.Transaction(func(tx *gorm.DB) error)` をサービス層で直接使用
- **インターフェース不要**: Repository は concrete struct。サービス層で必要になった時にインターフェースを定義
- **トランザクション**: サービス層が `tx` で新しい Repository インスタンスを生成する明示的パターン

---

## モデル定義

`db/schema.sql` に対応する 5 struct + IdpConfig (JSONB):

| Model | Table | PK |
|-------|-------|----|
| Tenant | tenants | TenantID (ULID) |
| User | users | UserID (ULID) |
| KratosUserMapping | kratos_user_mapping | UserID |
| ExternalIdpMapping | external_idp_mapping | ID (BIGSERIAL) |
| UserRole | user_roles | ID (BIGSERIAL) |

- `IdpConfig` は `database/sql/driver.Valuer` + `Scanner` を実装して JSONB 対応
- GORM タグで `column`, `primaryKey` を明示

---

## トランザクションパターン (Phase 4 での使用例)

```go
err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
    userRepo := repository.NewUserRepository(tx)
    kratosRepo := repository.NewKratosUserMappingRepository(tx)
    roleRepo := repository.NewUserRoleRepository(tx)

    if err := userRepo.Create(ctx, user); err != nil { return err }
    if err := kratosRepo.Create(ctx, mapping); err != nil { return err }
    return roleRepo.Create(ctx, role)
})
```

---

## DB 接続

```go
func Open(dsn string) (*gorm.DB, error)
```

---

## 依存

- `gorm.io/gorm`
- `gorm.io/driver/postgres`

---

## 完了条件

- [x] `id-broker/model/model.go` に全 GORM モデルが定義されている
- [x] `id-broker/database/database.go` に GORM 接続ラッパーがある
- [x] `id-broker/database/repository/` 配下に 5 つの Repository 実装がある
- [x] 全ファイルが `go build ./...` でコンパイル成功する
- [x] `go vet ./...` でエラーがない
