package app

import (
	"context"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	sharedaccess "github.com/distributed-programming-2026/lib/access"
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

type ShoppingListAccessChecker interface {
	CanViewShoppingList(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	CanEditShoppingList(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	ListShoppingLists(context.Context, uuid.UUID) (sharedaccess.ResourceRoles, error)
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
	products          ProductChecker
	inventoryAccess   InventoryAccessChecker
	listAccess        ShoppingListAccessChecker
}

func NewInventoryAccessCheckingService(svc *Service, inventoryAccess InventoryAccessChecker) *Service {
	svc.inventoryAccess = inventoryAccess
	return svc
}

func NewAccessCheckingService(svc *Service, listAccess ShoppingListAccessChecker) *Service {
	svc.listAccess = listAccess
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
