package events

import (
	"context"
	"uuid"

	inventoryevents "inventory/api/events"
	"shopping/internal/shopping/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
)

func parsePurchaseSource(input *domain.Replenishment, demand, list, plan, item, revision string) error {
	var err error
	if demand != "" {
		input.DemandID, err = parseID(demand)
		if err != nil {
			return err
		}
	}
	if list != "" {
		input.ListID, err = parseID(list)
		if err != nil {
			return err
		}
	}
	if input.DemandID != uuid.Nil() && input.ListID == uuid.Nil() {
		return domain.ErrInvalidPurchase
	}
	if plan == "" && item == "" && revision == "" {
		return nil
	}
	source := &domain.Source{}
	source.MealPlanID, err = parseID(plan)
	if err != nil {
		return err
	}
	source.MealItemID, err = parseID(item)
	if err != nil {
		return err
	}
	source.Revision, err = parseID(revision)
	if err != nil {
		return err
	}
	input.Source = source
	return nil
}

func (h *handler) confirmReplenishment(ctx context.Context, envelope event.Envelope) error {
	var payload inventoryevents.StockReplenished
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	purchaseID, err := parseID(payload.GetOperationId())
	if err != nil {
		return err
	}
	inventoryID, err := parseID(payload.GetInventoryId())
	if err != nil {
		return err
	}
	productID, err := parseID(payload.GetProductId())
	if err != nil {
		return err
	}
	input := domain.Replenishment{
		OperationID: purchaseID, InventoryID: inventoryID, ProductID: productID, Quantity: payload.GetQuantity(),
	}
	if err := parsePurchaseSource(&input, payload.DemandId, payload.ShoppingListId,
		payload.MealPlanId, payload.MealItemId, payload.Revision); err != nil {
		return err
	}
	return h.service.ConfirmReplenishment(ctx, input)
}

func (h *handler) resolvePurchase(ctx context.Context, envelope event.Envelope) error {
	var payload inventoryevents.PurchaseAllocationResolved
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	operation, err := parseID(payload.OperationId)
	if err != nil {
		return err
	}
	inventory, err := parseID(payload.InventoryId)
	if err != nil {
		return err
	}
	product, err := parseID(payload.ProductId)
	if err != nil {
		return err
	}
	input := domain.PurchaseResolution{
		Replenishment: domain.Replenishment{
			OperationID: operation, InventoryID: inventory, ProductID: product, Quantity: payload.Quantity,
		},
		Allocation: domain.PurchaseAllocation{
			ReservedQuantity: payload.ReservedQuantity, ResultVersion: payload.ResultVersion,
		},
	}
	if err := parsePurchaseSource(&input.Replenishment, payload.DemandId, payload.ShoppingListId,
		payload.MealPlanId, payload.MealItemId, payload.Revision); err != nil {
		return err
	}
	if payload.ReservationId != "" {
		input.Allocation.ReservationID, err = parseID(payload.ReservationId)
		if err != nil {
			return err
		}
	}
	return h.service.ResolvePurchaseAllocation(ctx, input)
}
