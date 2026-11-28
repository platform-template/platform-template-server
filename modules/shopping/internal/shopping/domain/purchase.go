package domain

import "uuid"

type PurchaseData struct {
	ID                 uuid.UUID
	DemandID           uuid.UUID
	ProductID          uuid.UUID
	InventoryID        uuid.UUID
	Quantity           int64
	Confirmed          bool
	Replenished        bool
	AllocationExpected *bool
	Allocation         *PurchaseAllocation
}

type Purchase struct{ data PurchaseData }

// Replenishment identifies the exact stock operation confirmed by Inventory.
type Replenishment struct {
	OperationID uuid.UUID
	InventoryID uuid.UUID
	ProductID   uuid.UUID
	Quantity    int64
	DemandID    uuid.UUID
	ListID      uuid.UUID
	Source      *Source
}

// PurchaseAllocation records the historical contribution of a purchase to a revision.
type PurchaseAllocation struct {
	ReservedQuantity int64
	ResultVersion    uint64
	ReservationID    uuid.UUID
}

type PurchaseResolution struct {
	Replenishment
	Allocation PurchaseAllocation
}

func (r PurchaseResolution) Valid() bool {
	a := r.Allocation
	return r.Replenishment.Valid() && r.DemandID != uuid.Nil() && r.ListID != uuid.Nil() &&
		r.Source != nil && r.Source.MealPlanID != uuid.Nil() && r.Source.MealItemID != uuid.Nil() &&
		r.Source.Revision != uuid.Nil() && a.ReservedQuantity >= 0 && a.ReservedQuantity <= r.Quantity &&
		((a.ReservedQuantity == 0 && a.ReservationID == uuid.Nil()) ||
			(a.ReservedQuantity > 0 && a.ReservationID != uuid.Nil() && a.ResultVersion > 0))
}

func (r Replenishment) Valid() bool {
	return r.OperationID != uuid.Nil() && r.InventoryID != uuid.Nil() && r.ProductID != uuid.Nil() && r.Quantity > 0
}

func NewPurchase(data PurchaseData) (*Purchase, error) {
	if data.ID == uuid.Nil() || data.DemandID == uuid.Nil() || data.ProductID == uuid.Nil() ||
		data.InventoryID == uuid.Nil() ||
		data.Quantity <= 0 ||
		data.Confirmed {
		return nil, ErrInvalidPurchase
	}
	return &Purchase{data: data}, nil
}
func (p *Purchase) Data() PurchaseData { return p.data }
