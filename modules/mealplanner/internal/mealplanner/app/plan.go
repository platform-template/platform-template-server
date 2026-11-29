package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"uuid"

	sharedaccess "github.com/distributed-programming-2026/lib/access"

	auditevents "audit/api/events"
	"mealplanner/internal/mealplanner/domain"
	"mealplanner/internal/mealplanner/infra/mysql"
)

func (s *Service) recordPlanAudit(ctx context.Context, actor uuid.UUID, plan *domain.Plan, action string) error {
	if s.dispatcherFactory == nil {
		return errors.New("event dispatcher is not configured")
	}
	metadata, err := json.Marshal(map[string]string{"name": plan.Name()})
	if err != nil {
		return fmt.Errorf("encode plan audit metadata: %w", err)
	}
	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(&auditevents.AuditRecordRequested{
		ActorId:      actor.String(),
		Action:       action,
		TargetType:   "meal_plan",
		TargetId:     plan.ID().String(),
		MetadataJson: metadata,
	})
}

func (s *Service) CreatePlan(ctx context.Context, owner uuid.UUID, name string) (*domain.Plan, error) {
	plan, err := domain.NewPlan(uuid.New(), owner, name)
	if err != nil {
		return nil, err
	}
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		if err := provider.Plan(ctx).Create(plan); err != nil {
			return err
		}
		if err := s.requestOwnerRegistration(ctx, plan.ID(), owner); err != nil {
			return err
		}
		return s.recordPlanAudit(ctx, owner, plan, "meal_plan.created")
	})
	if err != nil {
		return nil, fmt.Errorf("create meal plan: %w", err)
	}
	return plan, nil
}

func (s *Service) ListPlans(ctx context.Context, owner uuid.UUID) ([]*domain.Plan, error) {
	items, _, err := s.ListPlansWithRoles(ctx, owner)
	return items, err
}

func (s *Service) ListPlansWithRoles(
	ctx context.Context,
	owner uuid.UUID,
) ([]*domain.Plan, sharedaccess.ResourceRoles, error) {
	if owner == uuid.Nil() {
		return nil, nil, domain.ErrInvalidPlan
	}
	var plans []*domain.Plan
	var roles sharedaccess.ResourceRoles
	if s.planAccess != nil {
		var err error
		roles, err = s.planAccess.ListMealPlans(ctx, owner)
		if err != nil {
			return nil, nil, fmt.Errorf("list meal plan access: %w", err)
		}
	}
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		var err error
		if s.planAccess != nil {
			plans, err = provider.Plan(ctx).ListByIDs(roles.IDs())
		} else {
			plans, err = provider.Plan(ctx).List(owner)
		}
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list meal plans: %w", err)
	}
	if s.planAccess == nil {
		roles = make(sharedaccess.ResourceRoles, len(plans))
		for _, plan := range plans {
			roles[plan.ID()] = "owner"
		}
	}
	return plans, roles, nil
}

func (s *Service) GetPlan(ctx context.Context, owner, planID uuid.UUID) (*domain.Plan, error) {
	if owner == uuid.Nil() || planID == uuid.Nil() {
		return nil, domain.ErrInvalidPlan
	}
	if err := s.checkMealPlanAccess(ctx, owner, planID, false); err != nil {
		return nil, err
	}
	var plan *domain.Plan
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		var err error
		plan, err = s.getPlan(ctx, provider, owner, planID)
		if err != nil {
			return err
		}
		if plan == nil {
			return domain.ErrPlanNotFound
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("get meal plan: %w", err)
	}
	return plan, nil
}

func (s *Service) RenamePlan(ctx context.Context, owner, planID uuid.UUID, name string) error {
	if owner == uuid.Nil() || planID == uuid.Nil() {
		return domain.ErrInvalidPlan
	}
	if err := s.checkMealPlanAccess(ctx, owner, planID, true); err != nil {
		return err
	}
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		plan, err := s.getPlan(ctx, provider, owner, planID)
		if err != nil {
			return err
		}
		if plan == nil {
			return domain.ErrPlanNotFound
		}
		if plan.Name() == name {
			return nil
		}
		if err := plan.Rename(name); err != nil {
			return err
		}
		if err := provider.Plan(ctx).Update(plan); err != nil {
			return err
		}
		return s.recordPlanAudit(ctx, owner, plan, "meal_plan.renamed")
	})
	if err != nil {
		return fmt.Errorf("rename meal plan: %w", err)
	}
	return nil
}

func (s *Service) getPlan(
	ctx context.Context,
	provider *mysql.RepositoryProvider,
	owner, planID uuid.UUID,
) (*domain.Plan, error) {
	if s.planAccess != nil {
		return provider.Plan(ctx).GetByID(planID)
	}
	return provider.Plan(ctx).Get(owner, planID)
}

func (s *Service) checkMealPlanAccess(ctx context.Context, userID, planID uuid.UUID, edit bool) error {
	if s.planAccess == nil {
		return nil
	}
	var (
		allowed bool
		err     error
	)
	if edit {
		allowed, err = s.planAccess.CanEditMealPlan(ctx, userID, planID)
	} else {
		allowed, err = s.planAccess.CanViewMealPlan(ctx, userID, planID)
	}
	if err != nil {
		return fmt.Errorf("check meal plan access: %w", err)
	}
	if !allowed {
		return domain.ErrPlanNotFound
	}
	return nil
}
