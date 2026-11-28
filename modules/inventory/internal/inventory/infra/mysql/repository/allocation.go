package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"uuid"

	"inventory/internal/inventory/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	driver "github.com/go-sql-driver/mysql"
)

type allocationRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewAllocationRepository(ctx context.Context, client mysql.ClientContext) domain.AllocationRepository {
	return &allocationRepository{ctx: ctx, client: client}
}

// BindIdentity must be called within the same transaction as allocation or cancellation.
func (r *allocationRepository) BindIdentity(identity domain.AllocationIdentity) error {
	if identity.Revision == uuid.Nil() || identity.ActorID == uuid.Nil() || identity.PlanID == uuid.Nil() ||
		identity.ItemID == uuid.Nil() ||
		identity.ShoppingListID == uuid.Nil() ||
		len(identity.InventoryIDs) == 0 {
		return domain.ErrInvalidAllocation
	}
	identity.InventoryIDs = append([]uuid.UUID(nil), identity.InventoryIDs...)
	sort.Slice(
		identity.InventoryIDs,
		func(i, j int) bool { return identity.InventoryIDs[i].String() < identity.InventoryIDs[j].String() },
	)
	for index, id := range identity.InventoryIDs {
		if id == uuid.Nil() || (index > 0 && identity.InventoryIDs[index-1] == id) {
			return domain.ErrInvalidAllocation
		}
	}
	// ActorID is audit metadata, not part of the identity of a meal revision.
	legacyData, err := json.Marshal(identity)
	if err != nil {
		return fmt.Errorf("encode legacy allocation identity: %w", err)
	}
	legacyHash := sha256.Sum256(legacyData)
	identity.ActorID = uuid.Nil()
	data, err := json.Marshal(identity)
	if err != nil {
		return fmt.Errorf("encode allocation identity: %w", err)
	}
	hash := sha256.Sum256(data)
	// A duplicate INSERT followed by SELECT FOR UPDATE upgrades a shared lock
	// and can deadlock concurrent extensions. Acquire the exclusive lock with
	// an upsert instead. The zero hash is a transaction-local insertion marker.
	var unbound [32]byte
	_, err = r.client.ExecContext(
		r.ctx,
		"allocation.bind_identity",
		`INSERT INTO allocation_identities (revision,identity_hash) VALUES (?, ?)
		 ON DUPLICATE KEY UPDATE revision = allocation_identities.revision`,
		identity.Revision[:],
		unbound[:],
	)
	if err != nil {
		return fmt.Errorf("bind allocation identity: %w", err)
	}
	var existing []byte
	if err := r.client.QueryRowContext(r.ctx, "allocation.get_identity",
		`SELECT identity_hash FROM allocation_identities WHERE revision = ? FOR UPDATE`, identity.Revision[:]).
		Scan(&existing); err != nil {
		return fmt.Errorf("get allocation identity: %w", err)
	}
	if bytes.Equal(existing, hash[:]) {
		return nil
	}
	if bytes.Equal(existing, unbound[:]) {
		var existingID []byte
		err := r.client.QueryRowContext(r.ctx, "allocation.check_legacy",
			`SELECT id FROM allocation_operations WHERE id = ? FOR UPDATE`, identity.Revision[:]).Scan(&existingID)
		if err == nil {
			return domain.ErrAllocationIdentityMissing
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check existing allocation: %w", err)
		}
	} else if !bytes.Equal(existing, legacyHash[:]) {
		// A legacy hash can only be upgraded when the original actor is known.
		return domain.ErrAllocationConflict
	}
	_, err = r.client.ExecContext(r.ctx, "allocation.upgrade_identity",
		`UPDATE allocation_identities SET identity_hash = ? WHERE revision = ?`, hash[:], identity.Revision[:])
	return err
}

type allocationRequest struct {
	Inventories  []uuid.UUID
	Requirements []domain.ReservationItem
}

func canonicalAllocationRequest(
	inventoryIDs []uuid.UUID,
	requirements []domain.ReservationItem,
) (allocationRequest, [32]byte, error) {
	if _, err := domain.DistributePartial(inventoryIDs, requirements, nil); err != nil {
		return allocationRequest{}, [32]byte{}, err
	}

	request := allocationRequest{
		Inventories:  append([]uuid.UUID(nil), inventoryIDs...),
		Requirements: append([]domain.ReservationItem(nil), requirements...),
	}

	sort.Slice(request.Inventories, func(i, j int) bool {
		return request.Inventories[i].String() < request.Inventories[j].String()
	})

	sort.Slice(request.Requirements, func(i, j int) bool {
		return request.Requirements[i].ProductID.String() < request.Requirements[j].ProductID.String()
	})

	encoded, err := json.Marshal(request)
	if err != nil {
		return allocationRequest{}, [32]byte{}, err
	}

	return request, sha256.Sum256(encoded), nil
}

func (r *allocationRepository) Allocate(
	operationID uuid.UUID,
	inventoryIDs []uuid.UUID,
	requirements []domain.ReservationItem,
) (domain.AllocationResult, bool, error) {
	if operationID == uuid.Nil() {
		return domain.AllocationResult{}, false, domain.ErrInvalidAllocation
	}

	request, hash, err := canonicalAllocationRequest(inventoryIDs, requirements)
	if err != nil {
		return domain.AllocationResult{}, false, err
	}

	_, err = r.client.ExecContext(
		r.ctx,
		"allocation.insert",
		`INSERT INTO allocation_operations (id, request_hash) VALUES (?, ?)`,
		operationID[:],
		hash[:],
	)

	var mysqlErr *driver.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return r.existing(operationID, hash[:])
	}
	if err != nil {
		return domain.AllocationResult{}, false, fmt.Errorf("insert allocation: %w", err)
	}

	stocks, err := r.lockStocks(request.Inventories, request.Requirements)
	if err != nil {
		return domain.AllocationResult{}, false, err
	}

	result, err := domain.DistributePartial(request.Inventories, request.Requirements, stocks)
	if err != nil {
		return domain.AllocationResult{}, false, err
	}

	result.ResultVersion = 1

	for index := range result.Lines {
		line := &result.Lines[index]

		line.BatchVersion = result.ResultVersion
		line.ReservationID = allocationReservationID(operationID, line.InventoryID)
	}

	grouped := make(map[uuid.UUID][]domain.ReservationItem)

	for _, line := range result.Lines {
		grouped[line.InventoryID] = append(
			grouped[line.InventoryID],
			domain.ReservationItem{
				ProductID: line.ProductID,
				Quantity:  line.Quantity,
			},
		)
	}

	reservations := NewReservationRepository(r.ctx, r.client)

	for _, inventoryID := range request.Inventories {
		items := grouped[inventoryID]
		if len(items) == 0 {
			continue
		}

		reservation, err := domain.NewReservation(
			allocationReservationID(operationID, inventoryID),
			inventoryID,
			items,
		)
		if err != nil {
			return domain.AllocationResult{}, false, err
		}

		created, err := reservations.Reserve(reservation)
		if err != nil {
			return domain.AllocationResult{}, false, err
		}
		if !created {
			return domain.AllocationResult{}, false, errors.New("allocation reservation already exists")
		}
	}

	payload, err := json.Marshal(result)
	if err != nil {
		return domain.AllocationResult{}, false, err
	}

	_, err = r.client.ExecContext(
		r.ctx,
		"allocation.complete",
		`UPDATE allocation_operations SET result = ? WHERE id = ?`,
		payload,
		operationID[:],
	)
	if err != nil {
		return domain.AllocationResult{}, false, fmt.Errorf("complete allocation: %w", err)
	}

	return result, true, nil
}

func (r *allocationRepository) existing(id uuid.UUID, expected []byte) (domain.AllocationResult, bool, error) {
	var hash, payload []byte
	var cancelled, consumed bool
	err := r.client.QueryRowContext(r.ctx, "allocation.existing", `SELECT request_hash, result, cancelled, consumed FROM allocation_operations WHERE id = ? FOR UPDATE`, id[:]).
		Scan(&hash, &payload, &cancelled, &consumed)
	if err != nil {
		return domain.AllocationResult{}, false, fmt.Errorf("get allocation: %w", err)
	}
	if cancelled && len(hash) == 0 {
		return domain.AllocationResult{}, false, domain.ErrAllocationCancelled
	}
	if !bytes.Equal(hash, expected) {
		return domain.AllocationResult{}, false, domain.ErrAllocationConflict
	}
	if cancelled {
		return domain.AllocationResult{}, false, domain.ErrAllocationCancelled
	}
	if consumed {
		return domain.AllocationResult{}, false, domain.ErrReservationConsumed
	}
	if len(payload) == 0 {
		return domain.AllocationResult{}, false, errors.New("incomplete allocation")
	}
	var result domain.AllocationResult
	if err := json.Unmarshal(payload, &result); err != nil {
		return result, false, fmt.Errorf("decode allocation: %w", err)
	}
	normalizeAllocationResult(&result)

	return result, false, nil
}

func normalizeAllocationResult(result *domain.AllocationResult) {
	if result.ResultVersion == 0 {
		result.ResultVersion = 1
	}

	for index := range result.Lines {
		if result.Lines[index].BatchVersion == 0 {
			result.Lines[index].BatchVersion = 1
		}
	}
}

func allocationReservationID(operationID, inventoryID uuid.UUID) uuid.UUID {
	var input [32]byte
	copy(input[:16], operationID[:])
	copy(input[16:], inventoryID[:])
	hash := sha256.Sum256(input[:])
	var id uuid.UUID
	copy(id[:], hash[:16])
	id[6] = id[6]&0x0f | 0x80
	id[8] = id[8]&0x3f | 0x80
	return id
}

// Cancel requires a unit of work and serializes against Allocate on the operation row.
func (r *allocationRepository) Cancel(operationID uuid.UUID) (bool, error) {
	if operationID == uuid.Nil() {
		return false, domain.ErrInvalidAllocation
	}
	_, err := r.client.ExecContext(
		r.ctx,
		"allocation.cancel_marker",
		`INSERT INTO allocation_operations (id, request_hash, result, cancelled) VALUES (?, NULL, NULL, TRUE)`,
		operationID[:],
	)
	var mysqlErr *driver.MySQLError
	if err == nil {
		return true, nil
	}
	if !errors.As(err, &mysqlErr) || mysqlErr.Number != 1062 {
		return false, fmt.Errorf("insert cancellation marker: %w", err)
	}
	var payload []byte
	var cancelled, consumed bool
	err = r.client.QueryRowContext(r.ctx, "allocation.lock_for_cancel", `SELECT result, cancelled, consumed FROM allocation_operations WHERE id = ? FOR UPDATE`, operationID[:]).
		Scan(&payload, &cancelled, &consumed)
	if err != nil {
		return false, fmt.Errorf("lock allocation for cancellation: %w", err)
	}
	if cancelled {
		return false, nil
	}
	if consumed {
		return false, domain.ErrReservationConsumed
	}
	if len(payload) == 0 {
		return false, errors.New("incomplete allocation")
	}
	var result domain.AllocationResult
	if err := json.Unmarshal(payload, &result); err != nil {
		return false, fmt.Errorf("decode allocation for cancellation: %w", err)
	}
	reservations, err := allocationReservations(operationID, result)
	if err != nil {
		return false, err
	}

	repo := NewReservationRepository(r.ctx, r.client)

	for _, reservation := range reservations {
		if _, err := repo.Release(reservation.InventoryID, reservation.ReservationID); err != nil {
			return false, fmt.Errorf("release allocation reservation: %w", err)
		}
	}
	if _, err := r.client.ExecContext(
		r.ctx,
		"allocation.cancel",
		`UPDATE allocation_operations SET cancelled = TRUE WHERE id = ?`,
		operationID[:],
	); err != nil {
		return false, fmt.Errorf("cancel allocation: %w", err)
	}
	return true, nil
}

// Consume requires a completed, fully-reserved allocation. It serializes with cancellation
// on the allocation row so that a meal can be either cancelled or consumed, never both.
func (r *allocationRepository) Consume(operationID uuid.UUID) (bool, error) {
	if operationID == uuid.Nil() {
		return false, domain.ErrInvalidAllocation
	}
	var payload []byte
	var cancelled, consumed bool
	err := r.client.QueryRowContext(r.ctx, "allocation.lock_for_consumption", `SELECT result, cancelled, consumed FROM allocation_operations WHERE id = ? FOR UPDATE`, operationID[:]).
		Scan(&payload, &cancelled, &consumed)
	if errors.Is(err, sql.ErrNoRows) {
		return false, domain.ErrAllocationCancelled
	}
	if err != nil {
		return false, fmt.Errorf("lock allocation for consumption: %w", err)
	}
	if cancelled {
		return false, domain.ErrAllocationCancelled
	}
	if consumed {
		return false, nil
	}
	if len(payload) == 0 {
		return false, errors.New("incomplete allocation")
	}
	var result domain.AllocationResult
	if err := json.Unmarshal(payload, &result); err != nil {
		return false, fmt.Errorf("decode allocation for consumption: %w", err)
	}
	if len(result.Lines) == 0 || len(result.Shortages) != 0 {
		return false, domain.ErrInvalidAllocation
	}
	reservations, err := allocationReservations(operationID, result)
	if err != nil {
		return false, err
	}

	repo := NewReservationRepository(r.ctx, r.client)

	for _, reservation := range reservations {
		if _, err := repo.Consume(reservation.InventoryID, reservation.ReservationID); err != nil {
			return false, fmt.Errorf("consume allocation reservation: %w", err)
		}
	}
	if _, err := r.client.ExecContext(
		r.ctx,
		"allocation.consume",
		`UPDATE allocation_operations SET consumed = TRUE WHERE id = ?`,
		operationID[:],
	); err != nil {
		return false, fmt.Errorf("mark allocation consumed: %w", err)
	}
	return true, nil
}
