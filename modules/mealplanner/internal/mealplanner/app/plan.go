package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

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
	return s.CreatePlanWithSettings(ctx, owner, name, nil, "UTC")
}

func (s *Service) CreatePlanWithSettings(
	ctx context.Context,
	owner uuid.UUID,
	name string,
	inventoryIDs []uuid.UUID,
	timeZone string,
) (*domain.Plan, error) {
	if owner == uuid.Nil() {
		return nil, domain.ErrInvalidPlan
	}
	plan, err := domain.NewPlanWithSettings(uuid.New(), name, inventoryIDs, timeZone)
	if err != nil {
		return nil, err
	}
	if inventoryIDs != nil {
		if err := s.checkPlanInventoryEditors(ctx, owner, plan.InventoryIDs()); err != nil {
			return nil, err
		}
	}
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		if err := provider.Plan(ctx).Create(plan); err != nil {
			return err
		}
		if err := s.createOwner(ctx, provider, plan.ID(), owner); err != nil {
			return err
		}
		return s.recordPlanAudit(ctx, owner, plan, "meal_plan.created")
	})
	if err != nil {
		return nil, fmt.Errorf("create meal plan: %w", err)
	}
	return plan, nil
}

func (s *Service) checkPlanInventoryEditors(ctx context.Context, owner uuid.UUID, ids []uuid.UUID) error {
	if s.planning == nil || s.planning.Inventory == nil {
		return errors.New("inventory access checker is not configured")
	}
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.planning.Inventory.CheckEditors(checkCtx, owner, ids); err != nil {
		return fmt.Errorf("check plan inventories: %w", err)
	}
	return nil
}

func (s *Service) UpdatePlanInventories(
	ctx context.Context,
	owner, planID uuid.UUID,
	inventoryIDs []uuid.UUID,
) error {
	if owner == uuid.Nil() || planID == uuid.Nil() || len(inventoryIDs) == 0 {
		return domain.ErrInvalidPlan
	}
	// Check local plan access before invoking another module, then recheck it
	// under the same plan lock used by scheduling and membership changes.
	var plan *domain.Plan
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		var err error
		plan, err = s.getPlan(ctx, provider, owner, planID, domain.Editor)
		return err
	})
	if err != nil {
		return err
	}
	if plan == nil {
		return domain.ErrPlanNotFound
	}
	if err := plan.SetInventories(inventoryIDs); err != nil {
		return err
	}
	ids := plan.InventoryIDs()
	if err := s.checkPlanInventoryEditors(ctx, owner, ids); err != nil {
		return err
	}
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		current, err := s.getPlan(ctx, provider, owner, planID, domain.Editor)
		if err != nil {
			return err
		}
		if current == nil {
			return domain.ErrPlanNotFound
		}
		if slices.Equal(current.InventoryIDs(), ids) {
			return nil
		}
		if err := current.SetInventories(ids); err != nil {
			return err
		}
		if err := provider.Plan(ctx).Update(current); err != nil {
			return err
		}
		return s.recordPlanAudit(ctx, owner, current, "meal_plan.inventories_updated")
	})
	if err != nil {
		return fmt.Errorf("update meal plan inventories: %w", err)
	}
	return nil
}

func (s *Service) ListPlans(ctx context.Context, owner uuid.UUID) ([]*domain.Plan, error) {
	items, _, err := s.ListPlansWithRoles(ctx, owner)
	return items, err
}

func (s *Service) ListPlansWithRoles(
	ctx context.Context,
	owner uuid.UUID,
) ([]*domain.Plan, map[uuid.UUID]string, error) {
	if owner == uuid.Nil() {
		return nil, nil, domain.ErrInvalidPlan
	}
	roles := make(map[uuid.UUID]string)
	var plans []*domain.Plan
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		grants, err := p.Grant(ctx).ListByUser(owner)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(grants))
		for _, g := range grants {
			ids = append(ids, g.ResourceID())
			roles[g.ResourceID()] = string(g.Role())
		}
		plans, err = p.Plan(ctx).ListByIDs(ids)
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list meal plans: %w", err)
	}
	return plans, roles, nil
}

func (s *Service) GetPlan(ctx context.Context, owner, planID uuid.UUID) (*domain.Plan, error) {
	if owner == uuid.Nil() || planID == uuid.Nil() {
		return nil, domain.ErrInvalidPlan
	}
	var plan *domain.Plan
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		var err error
		plan, err = s.getPlan(ctx, provider, owner, planID, domain.Viewer)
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
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		plan, err := s.getPlan(ctx, provider, owner, planID, domain.Editor)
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
	p *mysql.RepositoryProvider,
	actor, planID uuid.UUID,
	required domain.Role,
) (*domain.Plan, error) {
	grants, err := lockMembers(ctx, p, planID)
	if errors.Is(err, domain.ErrAccessDenied) {
		return nil, domain.ErrPlanNotFound
	}
	if err != nil {
		return nil, err
	}
	grant, _, _ := findGrants(grants, actor, uuid.Nil())
	if grant == nil || !grant.Role().Allows(required) {
		return nil, domain.ErrPlanNotFound
	}
	return p.Plan(ctx).GetByID(planID)
}
