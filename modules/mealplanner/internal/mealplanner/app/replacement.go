package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"uuid"

	auditevents "audit/api/events"
	mealplannerevents "mealplanner/api/events"
	"mealplanner/internal/mealplanner/domain"
	"mealplanner/internal/mealplanner/infra/mysql"
)

// ReviseItem validates the replacement before touching the existing operation.
// The cancellation and replacement request are durable in the same transaction.
func (s *Service) ReviseItem(
	ctx context.Context,
	actor, itemID, expectedRevision uuid.UUID,
	input ScheduleInput,
) error {
	if itemID == uuid.Nil() || expectedRevision == uuid.Nil() {
		return domain.ErrInvalidItem
	}
	next, err := s.prepareAuthorizedItem(ctx, actor, input)
	if err != nil {
		return err
	}
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		if _, err := s.getPlan(ctx, p, actor, input.PlanID, domain.Editor); err != nil {
			return err
		}
		item, version, err := p.Item(ctx).Get(input.PlanID, itemID)
		if err != nil {
			return err
		}
		if item == nil {
			return domain.ErrItemNotFound
		}
		data := item.Data()
		if data.Revision != expectedRevision {
			return domain.ErrConcurrentUpdate
		}
		if s.dispatcherFactory == nil {
			return errors.New("event dispatcher is not configured")
		}
		if item.SameDefinition(next) && data.State != domain.Cancelling {
			return s.rescheduleRevision(ctx, p, item, version, actor, input.ScheduledAt)
		}
		changed, err := item.RequestReplacement(actor, next)
		if err != nil || !changed {
			return err
		}
		if err := p.Item(ctx).Update(item, version); err != nil {
			return err
		}
		request := &mealplannerevents.MealCancellationRequested{
			PlanId:         input.PlanID.String(),
			ItemId:         itemID.String(),
			Revision:       data.Revision.String(),
			ActorId:        actor.String(),
			ShoppingListId: data.ShoppingListID.String(),
		}
		for _, id := range data.InventoryIDs {
			request.InventoryIds = append(request.InventoryIds, id.String())
		}
		dispatcher := s.dispatcherFactory.NewDispatcher(ctx)
		if err := dispatcher.Dispatch(request); err != nil {
			return err
		}
		metadata, err := json.Marshal(map[string]string{
			auditRevisionKey: data.Revision.String(), "nextRevision": next.Data().Revision.String(),
		})
		if err != nil {
			return err
		}
		return dispatcher.Dispatch(&auditevents.AuditRecordRequested{
			ActorId: actor.String(), Action: "meal_item.revision_requested",
			TargetType: auditMealItemTarget, TargetId: itemID.String(), MetadataJson: metadata,
		})
	})
	if err != nil {
		return fmt.Errorf("revise meal item: %w", err)
	}
	return nil
}

func (s *Service) rescheduleRevision(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	item *domain.Item,
	version uint64,
	actor uuid.UUID,
	scheduledAt time.Time,
) error {
	previousTime := item.Data().ScheduledAt
	if err := item.Reschedule(scheduledAt); err != nil {
		return err
	}
	if previousTime.Equal(scheduledAt) {
		return nil
	}
	if err := p.Item(ctx).Update(item, version); err != nil {
		return err
	}
	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(&auditevents.AuditRecordRequested{
		ActorId: actor.String(), Action: "meal_item.rescheduled",
		TargetType: auditMealItemTarget, TargetId: item.Data().ID.String(),
	})
}
