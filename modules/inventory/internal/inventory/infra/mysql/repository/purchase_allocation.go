package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"uuid"

	"inventory/internal/inventory/domain"
)

func (r *allocationRepository) BindPurchase(id uuid.UUID, source *domain.MealPurchaseSource, created bool) error {
	if !created {
		return r.checkPurchaseSource(id, source)
	}
	if source == nil || source.DemandID == uuid.Nil() {
		return nil
	}
	_, err := r.client.ExecContext(r.ctx, "purchase.bind_source", `
		INSERT INTO meal_purchase_sources (operation_id,demand_id,list_id,plan_id,item_id,revision)
		VALUES (?,?,?,?,?,?)`,
		id[:], source.DemandID[:], source.ShoppingListID[:], source.PlanID[:], source.ItemID[:], source.Revision[:])
	return err
}

func (r *allocationRepository) checkPurchaseSource(id uuid.UUID, source *domain.MealPurchaseSource) error {
	existing, err := r.lockPurchase(id)
	if err != nil {
		return err
	}
	if existing == nil {
		if source != nil && source.DemandID != uuid.Nil() {
			return domain.ErrAllocationConflict
		}
		return nil
	}
	if source == nil || existing.Source != *source {
		return domain.ErrAllocationConflict
	}
	return nil
}

func (r *allocationRepository) lockPurchase(id uuid.UUID) (*domain.PurchaseAllocation, error) {
	purchase := &domain.PurchaseAllocation{
		OperationID: id,
	}
	var demand, list, plan, item, revision, inventory, product, reservation []byte
	err := r.client.QueryRowContext(r.ctx, "purchase.lock_source", `
		SELECT inventory_id,product_id,quantity FROM stock_replenishment_operations WHERE id = ? FOR UPDATE`, id[:]).Scan(
		&inventory, &product, &purchase.Quantity)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock replenishment operation: %w", err)
	}

	err = r.client.QueryRowContext(r.ctx, "purchase.lock_provenance", `
		SELECT demand_id,list_id,plan_id,item_id,revision,resolved,reserved_quantity,result_version,reservation_id
		FROM meal_purchase_sources WHERE operation_id = ? FOR UPDATE`, id[:]).Scan(
		&demand, &list, &plan, &item, &revision,
		&purchase.Resolved, &purchase.ReservedQuantity, &purchase.ResultVersion, &reservation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock purchase source: %w", err)
	}
	for _, pair := range []struct {
		raw []byte
		dst *uuid.UUID
	}{
		{
			demand,
			&purchase.Source.DemandID,
		},
		{
			list,
			&purchase.Source.ShoppingListID,
		},
		{
			plan,
			&purchase.Source.PlanID,
		},
		{
			item,
			&purchase.Source.ItemID,
		},
		{
			revision,
			&purchase.Source.Revision,
		},
		{
			inventory,
			&purchase.InventoryID,
		},
		{
			product,
			&purchase.ProductID,
		},
	} {
		if len(pair.raw) != 16 {
			return nil, domain.ErrInvalidAllocation
		}
		copy(pair.dst[:], pair.raw)
	}
	if len(reservation) != 0 && len(reservation) != 16 {
		return nil, domain.ErrInvalidAllocation
	}
	if len(reservation) == 16 {
		copy(purchase.ReservationID[:], reservation)
	}
	return purchase, nil
}

func (r *allocationRepository) ExtendForPurchase(
	identity domain.AllocationIdentity,
	requirements []domain.ReservationItem,
	operationID uuid.UUID,
	skip bool,
) (domain.AllocationResult, *domain.PurchaseAllocation, error) {
	if identity.ShoppingListID == uuid.Nil() ||
		!domain.ValidAllocationRoute(identity.ShoppingListID, identity.WeekStart, true) ||
		(skip && identity.WeekStart != "") {
		return domain.AllocationResult{}, nil, domain.ErrInvalidAllocation
	}
	purchase, err := r.lockPurchase(operationID)
	if err != nil {
		return domain.AllocationResult{}, nil, err
	}
	if purchase == nil || purchase.Source.Revision != identity.Revision || purchase.Source.PlanID != identity.PlanID ||
		purchase.Source.ItemID != identity.ItemID || purchase.Source.ShoppingListID != identity.ShoppingListID {
		return domain.AllocationResult{}, nil, domain.ErrAllocationConflict
	}
	if purchase.Resolved {
		return domain.AllocationResult{}, nil, nil
	}
	var result domain.AllocationResult
	var changed bool
	if !skip {
		result, changed, err = r.extend(identity.Revision, identity.InventoryIDs, requirements, purchase)
		if err != nil && !errors.Is(err, domain.ErrAllocationCancelled) &&
			!errors.Is(err, domain.ErrReservationConsumed) {
			return domain.AllocationResult{}, nil, err
		}
	}
	purchase.ResultVersion = result.ResultVersion
	if changed {
		for _, line := range result.Lines {
			if line.BatchVersion == result.ResultVersion && line.InventoryID == purchase.InventoryID &&
				line.ProductID == purchase.ProductID {
				purchase.ReservedQuantity = line.Quantity
				purchase.ReservationID = line.ReservationID
			}
		}
	}
	var reservation any
	if purchase.ReservationID != uuid.Nil() {
		reservation = purchase.ReservationID[:]
	}
	_, err = r.client.ExecContext(r.ctx, "purchase.resolve_allocation", `
		UPDATE meal_purchase_sources SET resolved=TRUE,reserved_quantity=?,result_version=?,reservation_id=?
		WHERE operation_id=?`, purchase.ReservedQuantity, purchase.ResultVersion, reservation, operationID[:])
	if err != nil {
		return domain.AllocationResult{}, nil, err
	}
	purchase.Resolved = true
	if !changed {
		result = domain.AllocationResult{}
	}
	return result, purchase, nil
}
