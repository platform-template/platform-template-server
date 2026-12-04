package app

import (
	"context"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	sharedaccess "github.com/distributed-programming-2026/lib/access"
	domainevent "github.com/distributed-programming-2026/lib/event"

	"recipes/internal/recipes/infra/mysql"
)

type DispatcherFactory interface {
	NewDispatcher(ctx context.Context) domainevent.Dispatcher
}

type Catalog interface {
	ValidateProduct(context.Context, uuid.UUID) error
}

type RecipeAccessChecker interface {
	CanViewRecipe(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	CanEditRecipe(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	ListRecipes(context.Context, uuid.UUID) (sharedaccess.ResourceRoles, error)
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
	catalog           Catalog
	access            RecipeAccessChecker
}

func NewAccessCheckingService(svc *Service, access RecipeAccessChecker) *Service {
	svc.access = access
	return svc
}

func NewService(
	unit uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider],
	dispatcherFactory DispatcherFactory,
	catalog Catalog,
) *Service {
	return &Service{
		unit:              unit,
		dispatcherFactory: dispatcherFactory,
		catalog:           catalog,
	}
}
