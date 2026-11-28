package repository

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"uuid"

	"shopping/internal/shopping/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	driver "github.com/go-sql-driver/mysql"
)

type purchaseRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewPurchaseRepository(ctx context.Context, client mysql.ClientContext) domain.PurchaseRepository {
	return &purchaseRepository{ctx: ctx, client: client}
}

func (r *purchaseRepository) Create(listID uuid.UUID, purchase *domain.Purchase) (bool, error) {
	data := purchase.Data()
	_, err := r.client.ExecContext(
		r.ctx,
		"purchase.create",
		`INSERT INTO shopping_purchases
		 (id,list_id,demand_id,product_id,inventory_id,quantity,confirmed,allocation_expected)
		 VALUES (?, ?, ?, ?, ?, ?, TRUE, ?)`,
		data.ID[:],
		listID[:],
		data.DemandID[:],
		data.ProductID[:],
		data.InventoryID[:],
		data.Quantity,
		data.AllocationExpected,
	)
	var mysqlErr *driver.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		var existingList, demandID, productID, inventoryID []byte
		var quantity int64
		if err := r.client.QueryRowContext(
			r.ctx,
			"purchase.get",
			`SELECT list_id,demand_id,product_id,inventory_id,quantity FROM shopping_purchases WHERE id = ? FOR UPDATE`,
			data.ID[:],
		).Scan(&existingList, &demandID, &productID, &inventoryID, &quantity); err != nil {
			return false, fmt.Errorf("get duplicate purchase: %w", err)
		}
		if !bytes.Equal(existingList, listID[:]) || !bytes.Equal(demandID, data.DemandID[:]) ||
			!bytes.Equal(productID, data.ProductID[:]) ||
			!bytes.Equal(inventoryID, data.InventoryID[:]) ||
			quantity != data.Quantity {
			return false, domain.ErrDemandConflict
		}
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("create purchase: %w", err)
	}
	return true, nil
}

func (r *purchaseRepository) List(listID, demandID uuid.UUID) ([]domain.PurchaseData, error) {
	rows, err := r.client.QueryContext(
		r.ctx,
		"purchase.list",
		`SELECT id, product_id, inventory_id, quantity, confirmed, replenished,
		 allocation_expected, reserved_quantity, allocation_version, reservation_id
		 FROM shopping_purchases WHERE list_id = ? AND demand_id = ? ORDER BY id`,
		listID[:],
		demandID[:],
	)
	if err != nil {
		return nil, fmt.Errorf("list purchases: %w", err)
	}
	defer rows.Close()
	purchases := make([]domain.PurchaseData, 0)
	for rows.Next() {
		var id, product, inventory []byte
		data := domain.PurchaseData{DemandID: demandID}
		var reserved *int64
		var version *uint64
		var reservation []byte
		if err := rows.Scan(&id, &product, &inventory, &data.Quantity, &data.Confirmed, &data.Replenished,
			&data.AllocationExpected, &reserved, &version, &reservation); err != nil {
			return nil, err
		}
		data.ID, err = parseBinaryUUID(id)
		if err != nil {
			return nil, err
		}
		data.ProductID, err = parseBinaryUUID(product)
		if err != nil {
			return nil, err
		}
		data.InventoryID, err = parseBinaryUUID(inventory)
		if err != nil {
			return nil, err
		}
		if reserved != nil && version != nil {
			data.Allocation = &domain.PurchaseAllocation{ReservedQuantity: *reserved, ResultVersion: *version}
			if reservation != nil {
				data.Allocation.ReservationID, err = parseBinaryUUID(reservation)
				if err != nil {
					return nil, err
				}
			}
		}
		purchases = append(purchases, data)
	}
	return purchases, rows.Err()
}

func (r *purchaseRepository) MarkReplenished(replenishment domain.Replenishment) error {
	// StockReplenished may also describe operations not initiated by Shopping.
	// A known operation must match the original purchase, including its quantity.
	purchase, err := r.lockPurchase(replenishment)
	if errors.Is(err, sql.ErrNoRows) {
		if replenishment.DemandID != uuid.Nil() || replenishment.ListID != uuid.Nil() {
			return domain.ErrDemandConflict
		}
		return nil
	}
	if err != nil {
		return err
	}
	if purchase.Replenished {
		return nil
	}
	_, err = r.client.ExecContext(
		r.ctx,
		"purchase.mark_replenished",
		`UPDATE shopping_purchases SET replenished = TRUE WHERE id = ? AND replenished = FALSE`,
		replenishment.OperationID[:],
	)
	if err != nil {
		return fmt.Errorf("mark purchase replenished: %w", err)
	}
	return nil
}
