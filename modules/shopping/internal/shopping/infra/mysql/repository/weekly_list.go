package repository

import (
	"fmt"
	"uuid"

	"shopping/internal/shopping/domain"
)

func (r *listRepository) EnsureWeekly(candidate *domain.List, planID uuid.UUID, weekStart string) (uuid.UUID, error) {
	id := candidate.ID()
	// The unique plan/week key serializes concurrent callers. Never overwrite the existing list.
	_, err := r.client.ExecContext(
		r.ctx, "shopping.list.ensure_weekly",
		`INSERT INTO shopping_lists (id, name, weekly_plan_id, week_start) VALUES (?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE id = id`,
		id[:], candidate.Name(), planID[:], weekStart,
	)
	if err != nil {
		return uuid.Nil(), fmt.Errorf("ensure weekly shopping list: %w", err)
	}

	// Read the current committed winner, including when a transaction waited on the unique key.
	var rawID []byte
	err = r.client.QueryRowContext(
		r.ctx, "shopping.list.get_weekly",
		`SELECT id FROM shopping_lists WHERE weekly_plan_id = ? AND week_start = ? FOR UPDATE`,
		planID[:], weekStart,
	).Scan(&rawID)
	if err != nil {
		return uuid.Nil(), fmt.Errorf("get weekly shopping list: %w", err)
	}
	return parseBinaryUUID(rawID)
}
