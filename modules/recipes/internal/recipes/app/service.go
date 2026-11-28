package app

import (
	"context"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	domainevent "github.com/distributed-programming-2026/lib/event"

	"recipes/internal/recipes/domain"
	"recipes/internal/recipes/infra/mysql"
)

type DispatcherFactory interface {
	NewDispatcher(ctx context.Context) domainevent.Dispatcher
}

type Catalog interface {
	ValidateProduct(context.Context, uuid.UUID) error
}

type ResourceOwnerRegistrar interface {
	RegisterOwner(context.Context, uuid.UUID, uuid.UUID) error
}

type RecipeAccessChecker interface {
	CanViewRecipe(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	CanEditRecipe(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	ListRecipes(context.Context, uuid.UUID) ([]uuid.UUID, error)
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
	catalog           Catalog
	owners            ResourceOwnerRegistrar
	access            RecipeAccessChecker
}

func NewAccessCheckingService(svc *Service, access RecipeAccessChecker) *Service {
	svc.access = access
	return svc
}

func NewAccessRegisteringService(svc *Service, owners ResourceOwnerRegistrar) *Service {
	svc.owners = owners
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

func (s *Service) Echo(ctx context.Context, body string) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		svc := domain.NewEchoService(
			provider.Echo(ctx),
			s.dispatcherFactory.NewDispatcher(ctx),
		)

		var err error
		id, err = svc.Echo(body)
		return err
	})
	if err != nil {
		return uuid.Nil(), err
	}
	return id, nil
}
