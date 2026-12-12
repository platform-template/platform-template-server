package app

import (
	"context"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	domainevent "github.com/distributed-programming-2026/lib/event"

	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/mysql"
)

type DispatcherFactory interface {
	NewDispatcher(ctx context.Context) domainevent.Dispatcher
}

type ProductChecker interface {
	ProductExists(context.Context, uuid.UUID) (bool, error)
}

type InventoryAccessChecker interface {
	CanEditInventory(context.Context, uuid.UUID, uuid.UUID) (bool, error)
}

type UserChecker interface {
	UserExists(context.Context, uuid.UUID) (bool, error)
}

type PlanAccessReader interface {
	GetPlanAccess(context.Context, uuid.UUID) (domain.PlanAccessSnapshot, error)
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
	products          ProductChecker
	inventoryAccess   InventoryAccessChecker
	users             UserChecker
	planAccess        PlanAccessReader
}

func NewPlanAccessCheckingService(svc *Service, reader PlanAccessReader) *Service {
	svc.planAccess = reader
	return svc
}

func NewInventoryAccessCheckingService(svc *Service, inventoryAccess InventoryAccessChecker) *Service {
	svc.inventoryAccess = inventoryAccess
	return svc
}

func NewUserCheckingService(svc *Service, users UserChecker) *Service {
	svc.users = users
	return svc
}

func NewProductCheckingService(svc *Service, products ProductChecker) *Service {
	svc.products = products
	return svc
}

func NewService(
	unit uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider],
	dispatcherFactory DispatcherFactory,
) *Service {
	return &Service{
		unit:              unit,
		dispatcherFactory: dispatcherFactory,
	}
}
