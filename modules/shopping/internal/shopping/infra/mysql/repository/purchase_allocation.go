package repository

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"uuid"

	"shopping/internal/shopping/domain"
)

// Lock the demand before the purchase, as in ConfirmPurchase. Read the purchase
// identity first without locking: its identity is immutable after insertion.
func (r *purchaseRepository) lockPurchase(input domain.Replenishment) (*domain.PurchaseData, error) {
	var demand, list []byte
	err := r.client.QueryRowContext(r.ctx, "purchase.identity",
		`SELECT demand_id,list_id FROM shopping_purchases WHERE id = ?`, input.OperationID[:]).
		Scan(&demand, &list)
	if err != nil {
		return nil, fmt.Errorf("find purchase: %w", err)
	}
	if (input.DemandID != uuid.Nil() && !bytes.Equal(demand, input.DemandID[:])) ||
		(input.ListID != uuid.Nil() && !bytes.Equal(list, input.ListID[:])) {
		return nil, domain.ErrDemandConflict
	}
	var plan, item, revision []byte
	err = r.client.QueryRowContext(r.ctx, "purchase.lock_demand",
		`SELECT meal_plan_id,meal_item_id,revision FROM shopping_demands WHERE id = ? AND list_id = ? FOR UPDATE`,
		demand, list).Scan(&plan, &item, &revision)
	if err != nil {
		return nil, fmt.Errorf("lock purchase demand: %w", err)
	}
	if source := input.Source; source != nil {
		if !bytes.Equal(plan, source.MealPlanID[:]) || !bytes.Equal(item, source.MealItemID[:]) ||
			!bytes.Equal(revision, source.Revision[:]) {
			return nil, domain.ErrDemandConflict
		}
	} else if input.DemandID != uuid.Nil() && revision != nil {
		return nil, domain.ErrDemandConflict
	}
	var inventory, product, reservation []byte
	var reserved *int64
	var version *uint64
	purchase := &domain.PurchaseData{ID: input.OperationID}
	err = r.client.QueryRowContext(r.ctx, "purchase.lock",
		`SELECT inventory_id,product_id,quantity,replenished,allocation_expected,
		        reserved_quantity,allocation_version,reservation_id
		 FROM shopping_purchases WHERE id = ? FOR UPDATE`, input.OperationID[:]).
		Scan(&inventory, &product, &purchase.Quantity, &purchase.Replenished,
			&purchase.AllocationExpected, &reserved, &version, &reservation)
	if err != nil {
		return nil, fmt.Errorf("lock purchase: %w", err)
	}
	if !bytes.Equal(inventory, input.InventoryID[:]) || !bytes.Equal(product, input.ProductID[:]) ||
		purchase.Quantity != input.Quantity {
		return nil, domain.ErrDemandConflict
	}
	if reserved != nil && version != nil {
		purchase.Allocation = &domain.PurchaseAllocation{ReservedQuantity: *reserved, ResultVersion: *version}
		if reservation != nil {
			purchase.Allocation.ReservationID, err = parseBinaryUUID(reservation)
			if err != nil {
				return nil, err
			}
		}
	}
	return purchase, nil
}

func (r *purchaseRepository) ResolveAllocation(input domain.PurchaseResolution) error {
	if !input.Valid() {
		return domain.ErrInvalidPurchase
	}
	purchase, err := r.lockPurchase(input.Replenishment)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrDemandConflict
	}
	if err != nil {
		return err
	}
	if purchase.AllocationExpected != nil && !*purchase.AllocationExpected {
		return domain.ErrDemandConflict
	}
	if purchase.Allocation != nil {
		if *purchase.Allocation != input.Allocation {
			return domain.ErrDemandConflict
		}
		return nil
	}
	var reservation any
	if input.Allocation.ReservationID != uuid.Nil() {
		reservation = input.Allocation.ReservationID[:]
	}
	// This does not advance the shortage snapshot or acknowledge StockReplenished.
	// Either event may arrive first. The stored version identifies the snapshot
	// that first included this additional reservation.
	_, err = r.client.ExecContext(r.ctx, "purchase.resolve_allocation",
		`UPDATE shopping_purchases
		 SET allocation_expected=TRUE,reserved_quantity=?,allocation_version=?,reservation_id=?
		 WHERE id=?`, input.Allocation.ReservedQuantity, input.Allocation.ResultVersion,
		reservation, input.OperationID[:])
	if err != nil {
		return fmt.Errorf("resolve purchase allocation: %w", err)
	}
	return nil
}
