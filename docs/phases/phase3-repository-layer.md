# Phase 3: Repository 層 (GORM ベース)

## 概要

GORM を使った Repository 層を実装する。UnitOfWork パターンでトランザクションを管理し、
ドメインモデルを公開インターフェースとすることで Service 層から GORM 依存を排除する。

---

## ディレクトリ構成

```
id-broker/
  database/
    database.go                      # gorm.Open ラッパー
    model/
      users.gen.go                   # GORM 生成モデル (gentool)
      tenants.gen.go
      kratos_user_mapping.gen.go
      user_roles.gen.go
      external_idp_mapping.gen.go
    repository/
      errors.go                      # ErrNotFound センチネルエラー
      tenant_repo.go                 # FindByEmailDomain
      user_repo.go                   # Create, FindByID, FindByEmailAndTenant, UpdateStatus
      kratos_mapping_repo.go         # Create, FindByKratosUserID
      external_idp_mapping_repo.go   # Create, FindByProviderAndSub
      user_role_repo.go              # Create, FindByUserID
    uow/
      uow.go                        # UnitOfWork + RepositoryManager
  domain/
    model/
      user.go                       # User エンティティ (集約ルート)
      tenant.go                     # Tenant エンティティ
      kratos_user_mapping.go        # KratosUserMapping 値オブジェクト
      user_role.go                  # UserRole 値オブジェクト
      external_idp_mapping.go       # ExternalIdpMapping 値オブジェクト
```

---

## 設計方針

- **UnitOfWork パターン**: `uow.UnitOfWork` インターフェースでトランザクション境界を抽象化
- **Repository インターフェース**: 全 Repository がインターフェースを定義。Service 層はインターフェースに依存
- **ドメインモデル分離**: Repository の公開 API は `domain/model` を使用し、GORM モデル (`database/model`) は Repository 内部に隠蔽
- **タイムスタンプ管理**: `CreatedAt`/`UpdatedAt` は Repository の Create 実装内で `time.Now()` を設定

---

## モデル定義

### GORM 生成モデル (`database/model/`)

`gorm.io/gen` (gentool) で `db/schema.sql` から自動生成。GORM タグ付き。

| Model | Table | PK |
|-------|-------|----|
| Tenant | tenants | TenantID (ULID) |
| User | users | UserID (ULID) |
| KratosUserMapping | kratos_user_mapping | UserID |
| ExternalIdpMapping | external_idp_mapping | ID (BIGSERIAL) |
| UserRole | user_roles | ID (BIGSERIAL) |

### ドメインモデル (`domain/model/`)

インフラ非依存。GORM タグなし、`CreatedAt`/`UpdatedAt`/auto-increment `ID` を含まない。

```go
type User struct {
    UserID   string
    TenantID string
    Email    string
    Status   string
}
```

---

## UoW + トランザクションパターン (Phase 4 での使用例)

```go
// トランザクション外の読み取り
repos := s.uow.NewRepositoryManager()
tenant, err := repos.TenantRepo().FindByEmailDomain(ctx, domain)

// トランザクション内の書き込み
err = s.uow.Do(ctx, func(ctx context.Context, repos uow.RepositoryManager) error {
    if err := repos.UserRepo().Create(ctx, user); err != nil { return err }
    if err := repos.KratosUserMappingRepo().Create(ctx, mapping); err != nil { return err }
    return repos.UserRoleRepo().Create(ctx, role)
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

- [x] `id-broker/database/model/*.gen.go` に全 GORM モデルが生成されている
- [x] `id-broker/domain/model/` にドメインモデルが定義されている
- [x] `id-broker/database/database.go` に GORM 接続ラッパーがある
- [x] `id-broker/database/repository/` 配下に 5 つの Repository 実装がある
- [x] `id-broker/database/uow/uow.go` に UnitOfWork 実装がある
- [x] Repository の公開 API がドメインモデルを使用している
- [x] 全ファイルが `go build ./...` でコンパイル成功する
- [x] `go vet ./...` でエラーがない
