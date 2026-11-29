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
	if err := s.checkMealPlanAccess(ctx, actor, planID, true); err != nil {
		return err
	}
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		plan, err := s.getPlan(ctx, p, actor, planID)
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
		if s.dispatcherFactory == nil {
			return errors.New("event dispatcher is not configured")
		}
		metadata, err := json.Marshal(map[string]string{"scheduledAt": scheduledAt.UTC().Format(time.RFC3339Nano)})
		if err != nil {
			return fmt.Errorf("encode meal item audit metadata: %w", err)
		}
		return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(&auditevents.AuditRecordRequested{
			ActorId: actor.String(), Action: "meal_item.rescheduled", TargetType: auditMealItemTarget,
			TargetId: itemID.String(), MetadataJson: metadata,
		})
	})
}
