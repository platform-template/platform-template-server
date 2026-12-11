package domain

import (
	"errors"
	"math"
	"uuid"
)

var (
	ErrInvalidDemand   = errors.New("invalid shopping demand")
	ErrAutomaticDemand = errors.New("automatic demand cannot be manually modified")
	ErrInvalidPurchase = errors.New("invalid purchase")
	ErrDemandConflict  = errors.New("shopping demand conflict")
	ErrInventoryAccess = errors.New("inventory access denied")
)

type Source struct {
	MealPlanID uuid.UUID
	MealItemID uuid.UUID
	Revision   uuid.UUID
}

type WeeklySourceState struct {
	ListID    uuid.UUID
	Cancelled bool
	Rejected  bool
}

type DemandData struct {
	ID                 uuid.UUID
	ListID             uuid.UUID
	ProductID          uuid.UUID
	Required           int64
	Purchased          int64
	AllocationShortage *int64
	Pending            int64
	Cancelled          bool
	Source             *Source
}

type Demand struct{ data DemandData }

func NewDemand(data DemandData) (*Demand, error) {
	if data.ID == uuid.Nil() || data.ListID == uuid.Nil() || data.ProductID == uuid.Nil() || data.Required <= 0 ||
		data.Purchased != 0 || data.Pending != 0 || data.AllocationShortage != nil ||
		data.Cancelled {
		return nil, ErrInvalidDemand
	}
	if data.Source != nil {
		source := *data.Source
		if source.MealPlanID == uuid.Nil() || source.MealItemID == uuid.Nil() || source.Revision == uuid.Nil() {
			return nil, ErrInvalidDemand
		}
		data.Source = &source
		shortage := data.Required
		data.AllocationShortage = &shortage
	}
	return &Demand{
		data: data,
	}, nil
}
func RestoreDemand(data DemandData) (*Demand, error) {
	if data.Purchased < 0 || data.Pending < 0 || data.Pending > data.Purchased ||
		(data.AllocationShortage != nil && (data.Source == nil || *data.AllocationShortage < 0)) {
		return nil, ErrInvalidDemand
	}
	purchased, cancelled := data.Purchased, data.Cancelled
	pending, shortage := data.Pending, data.AllocationShortage
	data.Purchased, data.Cancelled = 0, false
	data.Pending, data.AllocationShortage = 0, nil
	demand, err := NewDemand(data)
	if err != nil {
		return nil, err
	}
	demand.data.Purchased, demand.data.Cancelled = purchased, cancelled
	demand.data.Pending = pending

	if data.Source != nil && purchased > 0 {
		demand.data.AllocationShortage = nil
	}
	if shortage != nil {
		value := *shortage
		demand.data.AllocationShortage = &value
	}
	return demand, nil
}

func (d *Demand) Data() DemandData {
	result := d.data
	if result.Source != nil {
		source := *result.Source
		result.Source = &source
	}
	if result.AllocationShortage != nil {
		shortage := *result.AllocationShortage
		result.AllocationShortage = &shortage
	}
	return result
}
func (d *Demand) Remaining() int64 {
	if d.data.Cancelled {
		return 0
	}
	if d.data.AllocationShortage != nil {
		return *d.data.AllocationShortage
	}
	if d.data.Purchased >= d.data.Required {
		return 0
	}
	return d.data.Required - d.data.Purchased
}
func (d *Demand) ChangeManualQuantity(quantity int64) error {
	if d.data.Source != nil {
		return ErrAutomaticDemand
	}
	if d.data.Cancelled || quantity <= 0 || quantity < d.data.Purchased {
		return ErrInvalidDemand
	}
	d.data.Required = quantity
	return nil
}

func (d *Demand) AddManualQuantity(quantity int64) error {
	if d.data.Source != nil {
		return ErrAutomaticDemand
	}
	base := max(d.data.Required, d.data.Purchased)
	if !ValidQuantity(quantity) || base > MaxQuantity-quantity {
		return ErrInvalidDemand
	}
	return d.ChangeManualQuantity(base + quantity)
}
func (d *Demand) CancelSource(source Source) bool {
	if d.data.Source == nil || *d.data.Source != source || d.data.Cancelled {
		return false
	}
	d.data.Cancelled = true
	return true
}
func (d *Demand) RemoveManual() error {
	if d.data.Source != nil {
		return ErrAutomaticDemand
	}
	d.data.Cancelled = true
	return nil
}

func (d *Demand) ApplyPurchase(purchase *Purchase) (bool, error) {
	if purchase.data.DemandID != d.data.ID || purchase.data.ProductID != d.data.ProductID {
		return false, ErrInvalidPurchase
	}
	if purchase.data.Confirmed {
		return false, nil
	}
	if purchase.data.Quantity > math.MaxInt64-d.data.Purchased {
		return false, ErrInvalidPurchase
	}
	d.data.Purchased += purchase.data.Quantity
	purchase.data.Confirmed = true
	return true, nil
}

type DemandRepository interface {
	CreateManual(*Demand) error
	LockManualByProduct(listID, productID uuid.UUID) (*Demand, error)
	FindManualAddition(listID, actorID, operationID, productID uuid.UUID, quantity int64) (uuid.UUID, error)
	RecordManualAddition(listID, actorID, operationID, demandID, productID uuid.UUID, quantity int64) error
	List(listID uuid.UUID) ([]*Demand, error)
	Get(listID, demandID uuid.UUID) (*Demand, error)
	Lock(listID, demandID uuid.UUID) (*Demand, error)
	Update(*Demand) error
	LockSource(listID uuid.UUID, source Source) (bool, error)
	CancelSource(listID uuid.UUID, source Source) (bool, error)
	LockWeeklySource(weekStart string, source Source) (WeeklySourceState, error)
	BindWeeklySource(revision, listID uuid.UUID) error
	RejectWeeklySource(revision uuid.UUID) error
	CancelWeeklySource(weekStart string, source Source) (listID uuid.UUID, changed bool, err error)
	RegisterAllocation(revision uuid.UUID, version uint64, hash [32]byte) (bool, error)
	CreateAutomatic(*Demand) (bool, error)
	LockBySource(listID uuid.UUID, source Source) ([]*Demand, error)
	ListBySource(listID uuid.UUID, source Source) ([]*Demand, error)
}

func (d *Demand) ReconcileAutomatic(shortage int64) (bool, error) {
	if d.data.Source == nil || shortage < 0 {
		return false, ErrInvalidDemand
	}
	if d.data.Cancelled {
		if shortage == 0 {
			return false, nil
		}
		return false, ErrDemandConflict
	}
	if d.data.AllocationShortage != nil && shortage > *d.data.AllocationShortage {
		return false, ErrDemandConflict
	}
	if shortage > math.MaxInt64-d.data.Purchased {
		return false, ErrInvalidDemand
	}
	required := d.data.Purchased + shortage
	shortageChanged := d.data.AllocationShortage == nil || *d.data.AllocationShortage != shortage
	d.data.AllocationShortage = &shortage
	if required == 0 {
		d.data.Cancelled = true
		return true, nil
	}
	if required == d.data.Required {
		return shortageChanged, nil
	}
	d.data.Required = required
	return true, nil
}

type PurchaseRepository interface {
	Create(listID uuid.UUID, purchase *Purchase) (bool, error)
	List(listID, demandID uuid.UUID) ([]PurchaseData, error)
	MarkReplenished(Replenishment) error
	ResolveAllocation(PurchaseResolution) error
}
