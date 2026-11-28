package access

import (
	"context"
	"fmt"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

type OwnerRegistration struct {
	ResourceID uuid.UUID
	OwnerID    uuid.UUID
}

type OwnerBackfillRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewOwnerBackfillRepository(ctx context.Context, client mysql.ClientContext) *OwnerBackfillRepository {
	return &OwnerBackfillRepository{ctx: ctx, client: client}
}

// Pending locks one batch of historical owners. Publish and remove the rows
// in the same local transaction, so an interrupted backfill can be resumed.
func (r *OwnerBackfillRepository) Pending(limit int) ([]OwnerRegistration, error) {
	rows, err := r.client.QueryContext(
		r.ctx,
		"owner_backfill.pending",
		`SELECT resource_id, owner_id FROM owner_registration_backfill ORDER BY resource_id LIMIT ? FOR UPDATE`,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("load historical owners: %w", err)
	}
	defer rows.Close()

	registrations := make([]OwnerRegistration, 0, limit)
	for rows.Next() {
		var resourceID, ownerID []byte
		if err := rows.Scan(&resourceID, &ownerID); err != nil {
			return nil, fmt.Errorf("scan historical owner: %w", err)
		}
		if len(resourceID) != 16 || len(ownerID) != 16 {
			return nil, fmt.Errorf("invalid historical owner identifiers")
		}
		var registration OwnerRegistration
		copy(registration.ResourceID[:], resourceID)
		copy(registration.OwnerID[:], ownerID)
		if registration.ResourceID == uuid.Nil() || registration.OwnerID == uuid.Nil() {
			return nil, fmt.Errorf("historical owner identifiers must not be nil")
		}
		registrations = append(registrations, registration)
	}
	return registrations, rows.Err()
}

func (r *OwnerBackfillRepository) Complete(resourceID uuid.UUID) error {
	_, err := r.client.ExecContext(
		r.ctx,
		"owner_backfill.complete",
		`DELETE FROM owner_registration_backfill WHERE resource_id = ?`,
		resourceID[:],
	)
	if err != nil {
		return fmt.Errorf("complete historical owner registration: %w", err)
	}
	return nil
}
