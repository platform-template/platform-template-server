package repository

import (
	"bytes"
	"database/sql"
	"fmt"
	"uuid"

	"shopping/internal/shopping/domain"
)

func (r *demandRepository) lockSource(
	listID uuid.UUID,
	weekStart string,
	source domain.Source,
) (domain.WeeklySourceState, error) {
	var state domain.WeeklySourceState
	var list, week any
	if listID != uuid.Nil() {
		list = listID[:]
	}
	if weekStart != "" {
		week = weekStart
	}
	_, err := r.client.ExecContext(
		r.ctx, "demand.ensure_source",
		`INSERT INTO shopping_source_states (revision,list_id,meal_plan_id,meal_item_id,week_start)
		 VALUES (?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE revision = revision`,
		source.Revision[:], list, source.MealPlanID[:], source.MealItemID[:], week,
	)
	if err != nil {
		return state, fmt.Errorf("ensure demand source: %w", err)
	}
	var storedList, storedPlan, storedItem []byte
	var storedWeek sql.NullString
	err = r.client.QueryRowContext(
		r.ctx, "demand.lock_source",
		`SELECT list_id,meal_plan_id,meal_item_id,CAST(week_start AS CHAR),cancelled,rejected
		 FROM shopping_source_states WHERE revision = ? FOR UPDATE`,
		source.Revision[:],
	).Scan(&storedList, &storedPlan, &storedItem, &storedWeek, &state.Cancelled, &state.Rejected)
	if err != nil {
		return state, fmt.Errorf("lock demand source: %w", err)
	}
	if !bytes.Equal(storedPlan, source.MealPlanID[:]) || !bytes.Equal(storedItem, source.MealItemID[:]) ||
		storedWeek.Valid != (weekStart != "") || storedWeek.String != weekStart ||
		(weekStart == "" && !bytes.Equal(storedList, listID[:])) {
		return state, domain.ErrDemandConflict
	}
	if storedList != nil {
		state.ListID, err = parseBinaryUUID(storedList)
		if err != nil {
			return state, err
		}
	}
	return state, nil
}

func (r *demandRepository) LockWeeklySource(
	weekStart string,
	source domain.Source,
) (domain.WeeklySourceState, error) {
	return r.lockSource(uuid.Nil(), weekStart, source)
}

func (r *demandRepository) BindWeeklySource(revision, listID uuid.UUID) error {
	result, err := r.client.ExecContext(
		r.ctx, "demand.bind_weekly_source",
		`UPDATE shopping_source_states SET list_id = ?
		 WHERE revision = ? AND week_start IS NOT NULL AND list_id IS NULL AND NOT cancelled AND NOT rejected`,
		listID[:], revision[:],
	)
	if err != nil {
		return fmt.Errorf("bind weekly source: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("bind weekly source result: %w", err)
	}
	if affected != 1 {
		return domain.ErrDemandConflict
	}
	return nil
}

func (r *demandRepository) RejectWeeklySource(revision uuid.UUID) error {
	result, err := r.client.ExecContext(
		r.ctx, "demand.reject_weekly_source",
		`UPDATE shopping_source_states SET rejected = TRUE
		 WHERE revision = ? AND week_start IS NOT NULL AND list_id IS NULL AND NOT cancelled AND NOT rejected`,
		revision[:],
	)
	if err != nil {
		return fmt.Errorf("reject weekly source: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("reject weekly source result: %w", err)
	}
	if affected != 1 {
		return domain.ErrDemandConflict
	}
	return nil
}

func (r *demandRepository) CancelWeeklySource(
	weekStart string,
	source domain.Source,
) (uuid.UUID, bool, error) {
	state, err := r.LockWeeklySource(weekStart, source)
	if err != nil || state.Cancelled {
		return state.ListID, false, err
	}
	if err := r.cancelLockedSource(state.ListID, source); err != nil {
		return uuid.Nil(), false, err
	}
	return state.ListID, true, nil
}
