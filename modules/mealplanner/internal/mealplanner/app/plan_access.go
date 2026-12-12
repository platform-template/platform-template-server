package app

import (
	"context"
	"fmt"
	"uuid"

	mealplannerevents "mealplanner/api/events"
	"mealplanner/internal/mealplanner/domain"
	"mealplanner/internal/mealplanner/infra/mysql"
)

func canonicalPlanOwner(grants []*domain.Grant) uuid.UUID {
	var owner *domain.Grant
	for _, grant := range grants {
		if grant.Role() != domain.Owner {
			continue
		}
		if owner == nil || grant.GrantedAt().Before(owner.GrantedAt()) ||
			(grant.GrantedAt().Equal(owner.GrantedAt()) && grant.UserID().String() < owner.UserID().String()) {
			owner = grant
		}
	}
	if owner == nil {
		return uuid.Nil()
	}
	return owner.UserID()
}

func (s *Service) publishPlanAccess(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	plan *domain.Plan,
) error {
	grants, err := p.Grant(ctx).ListByResource(plan.ID())
	if err != nil {
		return err
	}
	owner := canonicalPlanOwner(grants)
	if owner == uuid.Nil() {
		return domain.ErrLastOwner
	}
	version, err := p.Plan(ctx).AdvanceAccessVersion(plan.ID())
	if err != nil {
		return err
	}
	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(planAccessPayload(plan, grants, owner, version))
}

func planAccessPayload(
	plan *domain.Plan,
	grants []*domain.Grant,
	owner uuid.UUID,
	version uint64,
) *mealplannerevents.MealPlanAccessChanged {
	payload := &mealplannerevents.MealPlanAccessChanged{
		PlanId:  plan.ID().String(),
		OwnerId: owner.String(),
		Version: version,
	}
	for _, id := range plan.InventoryIDs() {
		payload.InventoryIds = append(payload.InventoryIds, id.String())
	}
	for _, grant := range grants {
		payload.Members = append(payload.Members, &mealplannerevents.MealPlanAccessMember{
			UserId: grant.UserID().String(),
			Role:   string(grant.Role()),
		})
	}
	return payload
}

func (s *Service) publishCurrentPlanAccess(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	planID uuid.UUID,
) error {
	plan, err := p.Plan(ctx).GetByID(planID)
	if err != nil {
		return fmt.Errorf("get plan for access snapshot: %w", err)
	}
	if plan == nil {
		return domain.ErrPlanNotFound
	}
	return s.publishPlanAccess(ctx, p, plan)
}

func (s *Service) GetPlanAccess(
	ctx context.Context,
	planID uuid.UUID,
) (*mealplannerevents.MealPlanAccessChanged, error) {
	if planID == uuid.Nil() {
		return nil, domain.ErrInvalidPlan
	}
	var payload *mealplannerevents.MealPlanAccessChanged
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		grants, err := lockMembers(ctx, p, planID)
		if err != nil {
			return err
		}
		owner := canonicalPlanOwner(grants)
		if owner == uuid.Nil() {
			return domain.ErrPlanNotFound
		}
		plan, err := p.Plan(ctx).GetByID(planID)
		if err != nil {
			return err
		}
		if plan == nil {
			return domain.ErrPlanNotFound
		}
		version, err := p.Plan(ctx).GetAccessVersion(planID)
		if err != nil {
			return err
		}
		if version == 0 {
			version = 1
		}
		payload = planAccessPayload(plan, grants, owner, version)
		return nil
	})
	return payload, err
}

type WeeklyList struct {
	ID   uuid.UUID
	Name string
}

type weeklyListReader interface {
	ListWeeklyLists(context.Context, uuid.UUID) ([]WeeklyList, error)
}

func (s *Service) GetSharingPreview(
	ctx context.Context,
	actor, planID uuid.UUID,
) ([]uuid.UUID, []WeeklyList, error) {
	var inventoryIDs []uuid.UUID
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		plan, err := s.getPlan(ctx, p, actor, planID, domain.Owner)
		if err != nil {
			return err
		}
		if plan == nil {
			return domain.ErrPlanNotFound
		}
		inventoryIDs = plan.InventoryIDs()
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if s.planning == nil {
		return nil, nil, fmt.Errorf("shopping dependencies are not configured")
	}
	reader, ok := s.planning.Shopping.(weeklyListReader)
	if !ok {
		return nil, nil, fmt.Errorf("weekly list reader is not configured")
	}
	lists, err := reader.ListWeeklyLists(ctx, planID)
	if err != nil {
		return nil, nil, err
	}
	return inventoryIDs, lists, nil
}

func (s *Service) BackfillPlanAccess(ctx context.Context) error {
	for {
		var ids []uuid.UUID
		err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
			var err error
			ids, err = p.Plan(ctx).ListUnpublishedAccessIDs()
			return err
		})
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		for _, id := range ids {
			if err := s.backfillPlanAccess(ctx, id); err != nil {
				return err
			}
		}
	}
}

func (s *Service) backfillPlanAccess(ctx context.Context, id uuid.UUID) error {
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		if _, err := lockMembers(ctx, p, id); err != nil {
			return err
		}
		version, err := p.Plan(ctx).GetAccessVersion(id)
		if err != nil || version > 1 {
			return err
		}
		return s.publishCurrentPlanAccess(ctx, p, id)
	})
}

func newlyLinkedInventories(current, next []uuid.UUID) []uuid.UUID {
	existing := make(map[uuid.UUID]struct{}, len(current))
	for _, id := range current {
		existing[id] = struct{}{}
	}
	added := make([]uuid.UUID, 0, len(next))
	for _, id := range next {
		if _, ok := existing[id]; !ok {
			added = append(added, id)
		}
	}
	return added
}
