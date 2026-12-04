package app

import (
	"context"
	"errors"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"google.golang.org/protobuf/proto"

	sharedaccess "github.com/distributed-programming-2026/lib/access"
	domainevent "github.com/distributed-programming-2026/lib/event"

	"inventory/internal/inventory/infra/mysql"
)

type DispatcherFactory interface {
	NewDispatcher(ctx context.Context) domainevent.Dispatcher
}

type InventoryAccessChecker interface {
	CanViewInventory(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	CanEditInventory(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	ListInventories(context.Context, uuid.UUID) (sharedaccess.ResourceRoles, error)
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
	access            InventoryAccessChecker
}

func NewAccessCheckingService(svc *Service, access InventoryAccessChecker) *Service {
	svc.access = access
	return svc
}

type actorKey struct{}

func WithActor(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, actorKey{}, id)
}

func actorID(ctx context.Context) string {
	id, _ := ctx.Value(actorKey{}).(uuid.UUID)
	if id == uuid.Nil() {
		return ""
	}
	return id.String()
}

func (s *Service) dispatch(ctx context.Context, message proto.Message) error {
	if s.dispatcherFactory == nil {
		return errors.New("inventory event dispatcher is not configured")
	}
	dispatcher := s.dispatcherFactory.NewDispatcher(ctx)
	if err := dispatcher.Dispatch(message); err != nil {
		return err
	}
	record, err := auditRecord(message)
	if err != nil {
		return err
	}
	return dispatcher.Dispatch(record)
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
