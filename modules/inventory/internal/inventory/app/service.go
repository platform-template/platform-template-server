package app

import (
	"context"
	"errors"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"google.golang.org/protobuf/proto"

	domainevent "github.com/distributed-programming-2026/lib/event"

	"inventory/internal/inventory/infra/mysql"
)

type DispatcherFactory interface {
	NewDispatcher(ctx context.Context) domainevent.Dispatcher
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
	users             UserDirectory
}

type actorKey struct{}
type trustedInternalKey struct{}

// WithTrustedInternal marks an explicit invocation from the trusted internal
// transport, not an unauthenticated public request.
func WithTrustedInternal(ctx context.Context) context.Context {
	return context.WithValue(ctx, trustedInternalKey{}, true)
}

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

type UserDirectory interface {
	UserExists(context.Context, uuid.UUID) (bool, error)
}

func NewUserCheckingService(svc *Service, users UserDirectory) *Service {
	svc.users = users
	return svc
}
