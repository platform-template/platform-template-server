package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"uuid"

	auditevents "audit/api/events"
	shoppingevents "shopping/api/events"
	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/mysql"
)

func (s *Service) CancelShortages(ctx context.Context, actorID, listID uuid.UUID, source domain.Source) error {
	if actorID == uuid.Nil() || listID == uuid.Nil() || source.MealPlanID == uuid.Nil() ||
		source.MealItemID == uuid.Nil() ||
		source.Revision == uuid.Nil() {
		return domain.ErrInvalidDemand
	}
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		list, err := p.List(ctx).GetByID(listID)
		if err != nil {
			return err
		}
		if list == nil {
			return domain.ErrListNotFound
		}
		changed, err := p.Demand(ctx).CancelSource(listID, source)
		if err != nil || !changed {
			return err
		}
		return s.recordCancellation(ctx, actorID, listID, "", source)
	})
	if err != nil {
		return fmt.Errorf("cancel shortages: %w", err)
	}
	return nil
}

func (s *Service) CancelWeeklyShortages(
	ctx context.Context,
	actorID uuid.UUID,
	weekStart string,
	source domain.Source,
) error {
	if actorID == uuid.Nil() || source.MealPlanID == uuid.Nil() ||
		source.MealItemID == uuid.Nil() || source.Revision == uuid.Nil() {
		return domain.ErrInvalidDemand
	}
	if _, err := domain.WeeklyListName(weekStart); err != nil {
		return domain.ErrInvalidDemand
	}
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		listID, changed, err := p.Demand(ctx).CancelWeeklySource(weekStart, source)
		if err != nil || !changed {
			return err
		}
		return s.recordCancellation(ctx, actorID, listID, weekStart, source)
	})
	if err != nil {
		return fmt.Errorf("cancel weekly shortages: %w", err)
	}
	return nil
}

func (s *Service) recordCancellation(
	ctx context.Context,
	actorID, listID uuid.UUID,
	weekStart string,
	source domain.Source,
) error {
	if s.dispatcherFactory == nil {
		return errors.New("event dispatcher is not configured")
	}
	payload := &shoppingevents.ShortagesCancelled{
		PlanId:    source.MealPlanID.String(),
		ItemId:    source.MealItemID.String(),
		Revision:  source.Revision.String(),
		ActorId:   actorID.String(),
		WeekStart: weekStart,
	}
	if weekStart == "" {
		payload.ShoppingListId = listID.String()
	}
	dispatcher := s.dispatcherFactory.NewDispatcher(ctx)
	if err := dispatcher.Dispatch(payload); err != nil {
		return err
	}
	if listID == uuid.Nil() {
		return nil
	}
	metadata, err := json.Marshal(map[string]string{
		"planId":   source.MealPlanID.String(),
		"itemId":   source.MealItemID.String(),
		"revision": source.Revision.String(),
	})
	if err != nil {
		return err
	}
	return dispatcher.Dispatch(&auditevents.AuditRecordRequested{
		ActorId:      actorID.String(),
		Action:       "shopping_list.shortages_cancelled",
		TargetType:   auditListTarget,
		TargetId:     listID.String(),
		MetadataJson: metadata,
	})
}
