package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"uuid"

	auditevents "audit/api/events"
	inventoryevents "inventory/api/events"
	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/mysql"
)

func (s *Service) CancelMealAllocation(ctx context.Context, identity domain.AllocationIdentity) error {
	if identity.Revision == uuid.Nil() || identity.ActorID == uuid.Nil() || identity.PlanID == uuid.Nil() ||
		identity.ItemID == uuid.Nil() ||
		identity.ShoppingListID == uuid.Nil() ||
		len(identity.InventoryIDs) == 0 {
		return domain.ErrInvalidAllocation
	}
	if err := s.checkInventoryEditors(ctx, identity.ActorID, identity.InventoryIDs); err != nil {
		return err
	}
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		if err := requireInventories(ctx, p, identity.InventoryIDs); err != nil {
			return err
		}
		if err := p.Allocation(ctx).BindIdentity(identity); err != nil {
			return err
		}
		changed, err := p.Allocation(ctx).Cancel(identity.Revision)
		if err != nil || !changed {
			return err
		}
		if s.dispatcherFactory == nil {
			return errors.New("inventory event dispatcher is not configured")
		}
		metadata, err := json.Marshal(
			map[string]string{"planId": identity.PlanID.String(), "revision": identity.Revision.String()},
		)
		if err != nil {
			return err
		}
		dispatcher := s.dispatcherFactory.NewDispatcher(ctx)
		if err := dispatcher.Dispatch(
			&inventoryevents.AllocationCancelled{
				PlanId:         identity.PlanID.String(),
				ItemId:         identity.ItemID.String(),
				Revision:       identity.Revision.String(),
				ActorId:        identity.ActorID.String(),
				ShoppingListId: identity.ShoppingListID.String(),
			},
		); err != nil {
			return err
		}
		return dispatcher.
			Dispatch(
				&auditevents.AuditRecordRequested{
					ActorId:      identity.ActorID.String(),
					Action:       "allocation.cancelled",
					TargetType:   auditMealItemTarget,
					TargetId:     identity.ItemID.String(),
					MetadataJson: metadata,
				},
			)
	})
	if err != nil {
		return fmt.Errorf("cancel meal allocation: %w", err)
	}
	return nil
}
