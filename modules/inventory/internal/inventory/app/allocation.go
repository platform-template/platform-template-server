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
	PlanID                      uuid.UUID
	ItemID                      uuid.UUID
	Revision                    uuid.UUID
	ActorID                     uuid.UUID
	ShoppingListID              uuid.UUID
	InventoryIDs                []uuid.UUID
	Items                       []domain.ReservationItem
	Extend                      bool
	ReplenishmentOperationID    uuid.UUID
	SkipReplenishmentAllocation bool
	WeekStart                   string `json:",omitempty"`
}

func (s *Service) AllocateMeal(ctx context.Context, request MealAllocation) error {
	if request.PlanID == uuid.Nil() || request.ItemID == uuid.Nil() || request.Revision == uuid.Nil() ||
		request.ActorID == uuid.Nil() ||
		!request.ValidRoute() {
		return domain.ErrInvalidAllocation
	}
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		identity := domain.AllocationIdentity{
			Revision:       request.Revision,
			ActorID:        request.ActorID,
			PlanID:         request.PlanID,
			ItemID:         request.ItemID,
			ShoppingListID: request.ShoppingListID,
			InventoryIDs:   request.InventoryIDs,
			WeekStart:      request.WeekStart,
		}
		result, changed, err := s.allocate(ctx, p, request, identity)
		if errors.Is(err, domain.ErrAllocationCancelled) ||
			(request.Extend && errors.Is(err, domain.ErrReservationConsumed)) {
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
			ShoppingListId: identity.EventShoppingListID(),
			WeekStart:      identity.WeekStart,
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
				&inventoryevents.ReservationLine{
					ProductId: shortage.ProductID.String(),
					Quantity:  shortage.Quantity,
				},
			)
		}
		return s.dispatch(ctx, payload)
	})
	if err != nil {
		return fmt.Errorf("allocate meal: %w", err)
	}
	return nil
}

func (r MealAllocation) ValidRoute() bool {
	purchase := r.ReplenishmentOperationID != uuid.Nil()
	if (purchase && !r.Extend) || (r.SkipReplenishmentAllocation && (!purchase || r.WeekStart != "")) {
		return false
	}
	return domain.ValidAllocationRoute(r.ShoppingListID, r.WeekStart, purchase)
}

func (s *Service) allocate(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	request MealAllocation,
	identity domain.AllocationIdentity,
) (domain.AllocationResult, bool, error) {
	if request.SkipReplenishmentAllocation && request.ReplenishmentOperationID == uuid.Nil() {
		return domain.AllocationResult{}, false, domain.ErrInvalidAllocation
	}
	if !request.SkipReplenishmentAllocation {
		if err := requireInventories(ctx, p, request.InventoryIDs); err != nil {
			return domain.AllocationResult{}, false, err
		}
		if err := requireAllocationProducts(ctx, p, request.Items); err != nil {
			return domain.AllocationResult{}, false, err
		}
		if err := p.Allocation(ctx).BindIdentity(identity); err != nil {
			return domain.AllocationResult{}, false, err
		}
	}
	switch {
	case request.ReplenishmentOperationID != uuid.Nil():
		if !request.Extend {
			return domain.AllocationResult{}, false, domain.ErrInvalidAllocation
		}
		result, purchase, err := p.Allocation(ctx).ExtendForPurchase(
			identity, request.Items, request.ReplenishmentOperationID, request.SkipReplenishmentAllocation,
		)
		if err != nil || purchase == nil {
			return domain.AllocationResult{}, false, err
		}
		if err := s.dispatchPurchaseAllocation(ctx, purchase); err != nil {
			return domain.AllocationResult{}, false, err
		}
		return result, result.ResultVersion != 0, nil
	case request.Extend:
		return p.Allocation(ctx).Extend(request.Revision, request.InventoryIDs, request.Items)
	default:
		return p.Allocation(ctx).Allocate(request.Revision, request.InventoryIDs, request.Items)
	}
}

func (s *Service) dispatchPurchaseAllocation(ctx context.Context, purchase *domain.PurchaseAllocation) error {
	payload := &inventoryevents.PurchaseAllocationResolved{
		OperationId:      purchase.OperationID.String(),
		DemandId:         purchase.Source.DemandID.String(),
		MealPlanId:       purchase.Source.PlanID.String(),
		MealItemId:       purchase.Source.ItemID.String(),
		ShoppingListId:   purchase.Source.ShoppingListID.String(),
		Revision:         purchase.Source.Revision.String(),
		InventoryId:      purchase.InventoryID.String(),
		ProductId:        purchase.ProductID.String(),
		Quantity:         purchase.Quantity,
		ReservedQuantity: purchase.ReservedQuantity,
		ResultVersion:    purchase.ResultVersion,
	}
	if purchase.ReservationID != uuid.Nil() {
		payload.ReservationId = purchase.ReservationID.String()
	}
	if s.dispatcherFactory == nil {
		return errors.New("inventory event dispatcher is not configured")
	}

	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(payload)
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

func requireAllocationProducts(ctx context.Context, p *mysql.RepositoryProvider, items []domain.ReservationItem) error {
	for _, item := range items {
		product, err := p.Product(ctx).GetByID(item.ProductID)
		if err != nil {
			return err
		}
		if product == nil {
			return domain.ErrProductNotFound
		}
	}
	return nil
}
