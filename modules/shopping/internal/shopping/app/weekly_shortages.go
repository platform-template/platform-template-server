package app

import (
	"context"
	"errors"
	"uuid"

	shoppingevents "shopping/api/events"
	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/mysql"
)

func (s *Service) recordWeeklyShortages(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	result AllocationResult,
	hash [32]byte,
) error {
	repo := p.Demand(ctx)
	state, err := repo.LockWeeklySource(result.WeekStart, result.Source)
	if err != nil || state.Cancelled || state.Rejected {
		return err
	}
	registered, err := repo.RegisterAllocation(result.Source.Revision, result.Version, hash)
	if err != nil || !registered {
		return err
	}
	result.ListID = state.ListID
	if result.ListID == uuid.Nil() && len(result.Shortages) == 0 {
		return nil
	}
	if result.ListID == uuid.Nil() {
		listID, err := s.bindWeeklyShortages(ctx, p, result)
		if err != nil || listID == uuid.Nil() {
			return err
		}
		result.ListID = listID
	}
	created, changed, err := reconcileAutomaticDemands(ctx, p, result)
	if err != nil {
		return err
	}
	return s.recordShortageAudit(ctx, result, created, changed)
}

func (s *Service) bindWeeklyShortages(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	result AllocationResult,
) (uuid.UUID, error) {
	listID, err := s.ensureWeeklyList(ctx, p, result.ActorID, result.Source.MealPlanID, result.WeekStart)
	if errors.Is(err, domain.ErrAccessDenied) {
		return uuid.Nil(), s.rejectWeeklyShortages(ctx, p.Demand(ctx), result)
	}
	if err != nil {
		return uuid.Nil(), err
	}
	if err := p.Demand(ctx).BindWeeklySource(result.Source.Revision, listID); err != nil {
		return uuid.Nil(), err
	}
	result.ListID = listID
	if err := s.recordWeeklyBinding(ctx, result); err != nil {
		return uuid.Nil(), err
	}
	return listID, nil
}

func (s *Service) rejectWeeklyShortages(
	ctx context.Context,
	repo domain.DemandRepository,
	result AllocationResult,
) error {
	if err := repo.RejectWeeklySource(result.Source.Revision); err != nil {
		return err
	}
	if s.dispatcherFactory == nil {
		return errors.New("event dispatcher is not configured")
	}
	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(&shoppingevents.WeeklyShortagesRejected{
		PlanId:    result.Source.MealPlanID.String(),
		ItemId:    result.Source.MealItemID.String(),
		Revision:  result.Source.Revision.String(),
		ActorId:   result.ActorID.String(),
		WeekStart: result.WeekStart,
	})
}

func (s *Service) recordWeeklyBinding(ctx context.Context, result AllocationResult) error {
	if s.dispatcherFactory == nil {
		return errors.New("event dispatcher is not configured")
	}
	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(&shoppingevents.WeeklyShortagesRecorded{
		PlanId:         result.Source.MealPlanID.String(),
		ItemId:         result.Source.MealItemID.String(),
		Revision:       result.Source.Revision.String(),
		ActorId:        result.ActorID.String(),
		WeekStart:      result.WeekStart,
		ShoppingListId: result.ListID.String(),
	})
}
