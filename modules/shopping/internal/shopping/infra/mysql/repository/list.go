package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"uuid"

	"shopping/internal/shopping/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

type listRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewListRepository(ctx context.Context, client mysql.ClientContext) domain.ListRepository {
	return &listRepository{
		ctx:    ctx,
		client: client,
	}
}
func (r *listRepository) Create(plan *domain.List) error {
	id := plan.ID()
	_, err := r.client.ExecContext(
		r.ctx,
		"shopping.list.create",
		`INSERT INTO shopping_lists (id, name) VALUES (?, ?)`,
		id[:],
		plan.Name(),
	)
	if err != nil {
		return fmt.Errorf("create shopping list: %w", err)
	}
	return nil
}

func (r *listRepository) GetByID(listID uuid.UUID) (*domain.List, error) {
	return r.get(`SELECT name,weekly_plan_id FROM shopping_lists WHERE id = ?`, listID)
}

func (r *listRepository) get(query string, listID uuid.UUID, args ...any) (*domain.List, error) {
	args = append([]any{listID[:]}, args...)
	var name string
	var rawPlan []byte
	err := r.client.QueryRowContext(r.ctx, "shopping.list.get", query, args...).Scan(&name, &rawPlan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get shopping list: %w", err)
	}
	return restoreWeeklyList(listID, name, false, rawPlan)
}

func (r *listRepository) ListByIDs(ids []uuid.UUID) ([]*domain.List, error) {
	if len(ids) == 0 {
		return []*domain.List{}, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id[:])
	}
	rows, err := r.client.QueryContext(
		r.ctx,
		"shopping.list.list_accessible",
		`SELECT l.id, l.name, l.weekly_plan_id,
		    EXISTS (SELECT 1 FROM shopping_demands d WHERE d.list_id = l.id)
		    AND NOT EXISTS (
		        SELECT 1 FROM shopping_demands d
		        WHERE d.list_id = l.id AND (
		            (NOT d.cancelled AND (
		                (d.meal_plan_id IS NOT NULL AND (d.allocation_shortage IS NULL OR d.allocation_shortage > 0))
		                OR (d.meal_plan_id IS NULL AND d.required > d.purchased)
		            ))
		            OR EXISTS (
		                SELECT 1 FROM shopping_purchases p
		                WHERE p.demand_id = d.id AND p.confirmed AND NOT p.replenished
		            )
		        )
		    ) AS completed
		 FROM shopping_lists l WHERE l.id IN (`+placeholders+`) ORDER BY l.id`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("list accessible shopping lists: %w", err)
	}
	defer rows.Close()
	plans := make([]*domain.List, 0, len(ids))
	for rows.Next() {
		var rawID, rawPlan []byte
		var name string
		var completed bool
		if err := rows.Scan(&rawID, &name, &rawPlan, &completed); err != nil {
			return nil, err
		}
		id, err := parseBinaryUUID(rawID)
		if err != nil {
			return nil, err
		}
		plan, err := restoreWeeklyList(id, name, completed, rawPlan)
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}
func (r *listRepository) Update(plan *domain.List) error {
	id := plan.ID()
	result, err := r.client.ExecContext(
		r.ctx,
		"shopping.list.update",
		`UPDATE shopping_lists SET name = ? WHERE id = ?`,
		plan.Name(),
		id[:],
	)
	if err != nil {
		return fmt.Errorf("update shopping list: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update shopping list result: %w", err)
	}
	if affected == 0 {
		existing, err := r.GetByID(id)
		if err != nil {
			return err
		}
		if existing == nil {
			return domain.ErrListNotFound
		}
	}
	return nil
}

func restoreWeeklyList(id uuid.UUID, name string, completed bool, rawPlan []byte) (*domain.List, error) {
	list, err := domain.RestoreList(id, name, completed)
	if err != nil {
		return nil, err
	}
	if len(rawPlan) > 0 {
		plan, err := parseBinaryUUID(rawPlan)
		if err != nil {
			return nil, err
		}
		list.BindWeeklyPlan(plan)
	}
	return list, nil
}

func (r *listRepository) ListWeeklyLists(planID uuid.UUID) ([]*domain.List, error) {
	rows, err := r.client.QueryContext(r.ctx, "shopping.list.by_weekly_plan",
		"SELECT id,name FROM shopping_lists WHERE weekly_plan_id=? ORDER BY week_start", planID[:])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]*domain.List, 0)
	for rows.Next() {
		var rawID []byte
		var name string
		if err := rows.Scan(&rawID, &name); err != nil {
			return nil, err
		}
		id, err := parseBinaryUUID(rawID)
		if err != nil {
			return nil, err
		}
		list, err := domain.NewList(id, name)
		if err != nil {
			return nil, err
		}
		list.BindWeeklyPlan(planID)
		result = append(result, list)
	}
	return result, rows.Err()
}
