package uow

import (
	"context"

	"gorm.io/gorm"

	"github.com/tanan/id-broker-sample/id-broker/database/repository"
)

// RepositoryManager はトランザクション内外で利用可能なリポジトリ群を提供する。
type RepositoryManager interface {
	UserRepo() repository.UserRepository
	TenantRepo() repository.TenantRepository
	KratosUserMappingRepo() repository.KratosUserMappingRepository
	UserRoleRepo() repository.UserRoleRepository
	ExternalIdpMappingRepo() repository.ExternalIdpMappingRepository
}

// UnitOfWork はトランザクション境界を抽象化する。
//
// Do 内のコールバックが nil を返せば COMMIT、error を返せば ROLLBACK する。
// NewRepositoryManager はトランザクション外の読み取り用に RepositoryManager を返す。
type UnitOfWork interface {
	// Do はトランザクション内でコールバックを実行する。
	Do(ctx context.Context, fn func(ctx context.Context, repos RepositoryManager) error) error
	// NewRepositoryManager はトランザクション外の RepositoryManager を返す。
	NewRepositoryManager() RepositoryManager
}

// unitOfWork は UnitOfWork の GORM 実装。
type unitOfWork struct {
	db *gorm.DB
}

// NewUnitOfWork は GORM ベースの UnitOfWork を返す。
//
// Example:
//
//	uow := uow.NewUnitOfWork(db)
//	err := uow.Do(ctx, func(ctx context.Context, repos uow.RepositoryManager) error {
//	    return repos.UserRepo().Create(ctx, user)
//	})
func NewUnitOfWork(db *gorm.DB) UnitOfWork {
	return &unitOfWork{db: db}
}

func (u *unitOfWork) Do(ctx context.Context, fn func(ctx context.Context, repos RepositoryManager) error) error {
	return u.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repos := newRepositoryManager(tx)
		return fn(ctx, repos)
	})
}

func (u *unitOfWork) NewRepositoryManager() RepositoryManager {
	return newRepositoryManager(u.db)
}

// repositoryManager は RepositoryManager の GORM 実装。
type repositoryManager struct {
	db *gorm.DB
}

func newRepositoryManager(db *gorm.DB) *repositoryManager {
	return &repositoryManager{db: db}
}

func (rm *repositoryManager) UserRepo() repository.UserRepository {
	return repository.NewUserRepository(rm.db)
}

func (rm *repositoryManager) TenantRepo() repository.TenantRepository {
	return repository.NewTenantRepository(rm.db)
}

func (rm *repositoryManager) KratosUserMappingRepo() repository.KratosUserMappingRepository {
	return repository.NewKratosUserMappingRepository(rm.db)
}

func (rm *repositoryManager) UserRoleRepo() repository.UserRoleRepository {
	return repository.NewUserRoleRepository(rm.db)
}

func (rm *repositoryManager) ExternalIdpMappingRepo() repository.ExternalIdpMappingRepository {
	return repository.NewExternalIdpMappingRepository(rm.db)
}
