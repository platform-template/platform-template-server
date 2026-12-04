package app

import (
	"context"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	domainevent "github.com/distributed-programming-2026/lib/event"

	"recipes/internal/recipes/infra/mysql"
)

type DispatcherFactory interface {
	NewDispatcher(ctx context.Context) domainevent.Dispatcher
}

type Catalog interface {
	ValidateProduct(context.Context, uuid.UUID) error
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
	catalog           Catalog
	users             UserDirectory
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

type UserDirectory interface {
	UserExists(context.Context, uuid.UUID) (bool, error)
}

func NewUserCheckingService(svc *Service, users UserDirectory) *Service {
	svc.users = users
	return svc
}
