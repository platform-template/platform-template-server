package domain

import "uuid"

type PurchaseData struct {
	ID          uuid.UUID
	DemandID    uuid.UUID
	ProductID   uuid.UUID
	InventoryID uuid.UUID
	Quantity    int64
	Confirmed   bool
	Replenished bool
}

type Purchase struct{ data PurchaseData }

// Replenishment identifies the exact stock operation confirmed by Inventory.
type Replenishment struct {
	OperationID uuid.UUID
	InventoryID uuid.UUID
	ProductID   uuid.UUID
	Quantity    int64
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
