package app

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	inventoryevents "inventory/api/events"
	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/mysql"
)

type MealAllocation struct {
	PlanID         uuid.UUID
	ItemID         uuid.UUID
	Revision       uuid.UUID
	ActorID        uuid.UUID
	ShoppingListID uuid.UUID
	InventoryIDs   []uuid.UUID
	Items          []domain.ReservationItem
	Extend         bool
}

func (s *Service) AllocateMeal(ctx context.Context, request MealAllocation) error {
	if request.PlanID == uuid.Nil() || request.ItemID == uuid.Nil() || request.Revision == uuid.Nil() ||
		request.ActorID == uuid.Nil() ||
		request.ShoppingListID == uuid.Nil() {
		return domain.ErrInvalidAllocation
	}
	if err := s.checkInventoryEditors(ctx, request.ActorID, request.InventoryIDs); err != nil {
		return err
	}
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		if err := requireInventories(ctx, p, request.InventoryIDs); err != nil {
			return err
		}
		for _, item := range request.Items {
			product, err := p.Product(ctx).GetByID(item.ProductID)
			if err != nil {
				return err
			}
			if product == nil {
				return domain.ErrProductNotFound
			}
		}
		identity := domain.AllocationIdentity{
			Revision:       request.Revision,
			ActorID:        request.ActorID,
			PlanID:         request.PlanID,
			ItemID:         request.ItemID,
			ShoppingListID: request.ShoppingListID,
			InventoryIDs:   request.InventoryIDs,
		}
		if err := p.Allocation(ctx).BindIdentity(identity); err != nil {
			return err
		}
		var result domain.AllocationResult
		var changed bool
		var err error
		if request.Extend {
			result, changed, err = p.Allocation(ctx).Extend(request.Revision, request.InventoryIDs, request.Items)
		} else {
			result, changed, err = p.Allocation(ctx).Allocate(request.Revision, request.InventoryIDs, request.Items)
		}
		if errors.Is(err, domain.ErrAllocationCancelled) {
			return nil
		}
		if err != nil || !changed {
			return err
		}
		if s.dispatcherFactory == nil {
			return errors.New("inventory event dispatcher is not configured")
		}
		payload := &inventoryevents.AllocationCompleted{
			PlanId:         request.PlanID.String(),
			ItemId:         request.ItemID.String(),
			Revision:       request.Revision.String(),
			ActorId:        request.ActorID.String(),
			ShoppingListId: request.ShoppingListID.String(),
			ResultVersion:  result.ResultVersion,
		}
		for _, line := range result.Lines {
			payload.Allocations = append(
				payload.Allocations,
				&inventoryevents.AllocationLine{
					InventoryId:   line.InventoryID.String(),
					ReservationId: line.ReservationID.String(),
					ProductId:     line.ProductID.String(),
					Quantity:      line.Quantity,
				},
			)
		}
		for _, shortage := range result.Shortages {
			payload.Shortages = append(
				payload.Shortages,
				&inventoryevents.ReservationLine{ProductId: shortage.ProductID.String(), Quantity: shortage.Quantity},
			)
		}
		return s.dispatch(ctx, payload)
	})
	if err != nil {
		return fmt.Errorf("allocate meal: %w", err)
	}
	return nil
}

func (s *Service) checkInventoryEditors(
	ctx context.Context,
	actor uuid.UUID,
	inventoryIDs []uuid.UUID,
) error {
	if s.access == nil {
		return nil
	}
	for _, inventoryID := range inventoryIDs {
		allowed, err := s.access.CanEditInventory(ctx, actor, inventoryID)
		if err != nil {
			return fmt.Errorf("check inventory access: %w", err)
		}
		if !allowed {
			return domain.ErrInventoryNotFound
		}
	}
	return nil
}

func requireInventories(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	inventoryIDs []uuid.UUID,
) error {
	for _, inventoryID := range inventoryIDs {
		inventory, err := p.Inventory(ctx).GetByID(inventoryID)
		if err != nil {
			return err
		}
		if inventory == nil {
			return domain.ErrInventoryNotFound
		}
	}
	return nil
}
