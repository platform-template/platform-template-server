package app

import (
	"context"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	domainevent "github.com/distributed-programming-2026/lib/event"

	"mealplanner/internal/mealplanner/domain"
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

type ResourceOwnerRegistrar interface {
	RegisterOwner(context.Context, uuid.UUID, uuid.UUID) error
}

type MealPlanAccessChecker interface {
	CanViewMealPlan(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	CanEditMealPlan(context.Context, uuid.UUID, uuid.UUID) (bool, error)
	ListMealPlans(context.Context, uuid.UUID) ([]uuid.UUID, error)
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
	planning          *PlanningDependencies
	owners            ResourceOwnerRegistrar
	planAccess        MealPlanAccessChecker
}

func NewAccessCheckingService(svc *Service, access MealPlanAccessChecker) *Service {
	svc.planAccess = access
	return svc
}

func NewAccessRegisteringService(svc *Service, owners ResourceOwnerRegistrar) *Service {
	svc.owners = owners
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
