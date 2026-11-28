package domain

import "uuid"

type MealPurchaseSource struct {
	ShoppingListID uuid.UUID
	PlanID         uuid.UUID
	ItemID         uuid.UUID
	Revision       uuid.UUID
	DemandID       uuid.UUID
}

func (s MealPurchaseSource) Automatic() bool {
	return s.Revision != uuid.Nil()
}

func (s MealPurchaseSource) Valid() bool {
	if s.ShoppingListID == uuid.Nil() {
		return false
	}
	if s.PlanID == uuid.Nil() && s.ItemID == uuid.Nil() && s.Revision == uuid.Nil() {
		return s.DemandID != uuid.Nil()
	}
	return s.PlanID != uuid.Nil() && s.ItemID != uuid.Nil() && s.Revision != uuid.Nil()
}

// PurchaseAllocation is historical attribution of a single extension to a
// replenishment operation. It is not a physical batch or current reservation.
type PurchaseAllocation struct {
	OperationID      uuid.UUID
	Source           MealPurchaseSource
	InventoryID      uuid.UUID
	ProductID        uuid.UUID
	Quantity         int64
	ReservedQuantity int64
	ResultVersion    uint64
	ReservationID    uuid.UUID
	Resolved         bool
}
