package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"uuid"

	auditevents "audit/api/events"
	"mealplanner/internal/mealplanner/domain"
	"mealplanner/internal/mealplanner/infra/mysql"
)

func (s *Service) RescheduleItem(ctx context.Context, actor, planID, itemID uuid.UUID, scheduledAt time.Time) error {
	if err := validateItemOperation(actor, planID, itemID); err != nil || scheduledAt.IsZero() {
		if err != nil {
			return err
		}
		return domain.ErrInvalidItem
	}
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		plan, err := s.getPlan(ctx, p, actor, planID, domain.Editor)
		if err != nil || plan == nil {
			if err != nil {
				return err
			}
			return domain.ErrPlanNotFound
		}
		item, version, err := p.Item(ctx).Get(planID, itemID)
		if err != nil {
			return err
		}
		if item == nil {
			return domain.ErrItemNotFound
		}
		return s.rescheduleLoadedItem(ctx, p, actor, plan, item, version, scheduledAt)
	})
}

func (s *Service) rescheduleLoadedItem(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	actor uuid.UUID,
	plan *domain.Plan,
	item *domain.Item,
	version uint64,
	scheduledAt time.Time,
) error {
	data := item.Data()
	if data.State == domain.Cancelling && data.PendingReplacement != nil {
		if data.PendingReplacement.Data.ScheduledAt.Equal(scheduledAt) {
			return nil
		}
		return domain.ErrConcurrentUpdate
	}
	switch data.State {
	case domain.Planning, domain.Missing, domain.Ready:
	default:
		return domain.ErrInvalidTransition
	}
	if len(plan.InventoryIDs()) > 0 {
		oldWeek, err := weekStart(data.ScheduledAt, plan.TimeZone())
		if err != nil {
			return err
		}
		newWeek, err := weekStart(scheduledAt, plan.TimeZone())
		if err != nil {
			return err
		}
		if oldWeek != newWeek {
			return s.rescheduleAcrossWeeks(ctx, p, actor, item, version, scheduledAt, newWeek)
		}
	}
	if data.ScheduledAt.Equal(scheduledAt) {
		return nil
	}
	if err := item.Reschedule(scheduledAt); err != nil {
		return err
	}
	if err := p.Item(ctx).Update(item, version); err != nil {
		return err
	}
	if s.dispatcherFactory == nil {
		return errors.New("event dispatcher is not configured")
	}
	metadata, err := json.Marshal(map[string]string{"scheduledAt": scheduledAt.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return fmt.Errorf("encode meal item audit metadata: %w", err)
	}
	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(&auditevents.AuditRecordRequested{
		ActorId:      actor.String(),
		Action:       "meal_item.rescheduled",
		TargetType:   auditMealItemTarget,
		TargetId:     data.ID.String(),
		MetadataJson: metadata,
	})
}

// Moving a meal across weeks must move its shortage as well. Use the existing
// compensation/replacement flow, preserving the original recipe and inventories.
func (s *Service) rescheduleAcrossWeeks(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	actor uuid.UUID,
	item *domain.Item,
	version uint64,
	scheduledAt time.Time,
	week string,
) error {
	if s.planning == nil || s.planning.Inventory == nil || s.planning.Shopping == nil {
		return errors.New("planning dependencies are not configured")
	}
	data := item.Data()
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.planning.Inventory.CheckEditors(checkCtx, actor, data.InventoryIDs); err != nil {
		return fmt.Errorf("check meal inventories: %w", err)
	}
	listID, err := s.planning.Shopping.EnsureWeeklyList(checkCtx, actor, data.PlanID, week)
	if err != nil {
		return fmt.Errorf("ensure destination weekly list: %w", err)
	}
	data.ScheduledAt = scheduledAt
	data.ShoppingListID = listID
	data.Revision = uuid.New()
	next, err := domain.NewItem(data)
	if err != nil {
		return err
	}
	return s.requestReplacement(ctx, p, actor, item, version, next)
}
