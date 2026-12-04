package app

import (
	"context"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	domainevent "github.com/distributed-programming-2026/lib/event"

	"mealplanner/internal/mealplanner/infra/mysql"
)

const (
	auditMealItemTarget = "meal_item"
	auditPlanIDKey      = "planId"
	auditRevisionKey    = "revision"
)

type DispatcherFactory interface {
	NewDispatcher(ctx context.Context) domainevent.Dispatcher
}

type UserDirectory interface {
	UserExists(context.Context, uuid.UUID) (bool, error)
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
	planning          *PlanningDependencies
	users             UserDirectory
}

func NewUserCheckingService(svc *Service, users UserDirectory) *Service {
	svc.users = users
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
