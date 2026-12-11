package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"uuid"

	"mealplanner/internal/mealplanner/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

type planRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewPlanRepository(ctx context.Context, client mysql.ClientContext) domain.PlanRepository {
	return &planRepository{
		ctx:    ctx,
		client: client,
	}
}

func (r *planRepository) Create(plan *domain.Plan) error {
	id := plan.ID()
	inventories, err := json.Marshal(plan.InventoryIDs())
	if err != nil {
		return fmt.Errorf("encode meal plan inventories: %w", err)
	}
	_, err = r.client.ExecContext(r.ctx, "mealplan.create",
		"INSERT INTO meal_plans (id,name,inventory_ids,time_zone) VALUES (?,?,?,?)",
		id[:], plan.Name(), inventories, plan.TimeZone())
	return err
}

func (r *planRepository) GetByID(planID uuid.UUID) (*domain.Plan, error) {
	var name, timeZone string
	var inventories []byte
	err := r.client.QueryRowContext(r.ctx, "mealplan.get",
		"SELECT name,inventory_ids,time_zone FROM meal_plans WHERE id = ?", planID[:]).
		Scan(&name, &inventories, &timeZone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return restorePlan(planID, name, inventories, timeZone)
}

func restorePlan(id uuid.UUID, name string, inventories []byte, timeZone string) (*domain.Plan, error) {
	var ids []uuid.UUID
	if err := json.Unmarshal(inventories, &ids); err != nil {
		return nil, fmt.Errorf("decode meal plan inventories: %w", err)
	}
	if len(ids) == 0 {
		ids = nil
	}
	return domain.NewPlanWithSettings(id, name, ids, timeZone)
}

func (r *planRepository) ListByIDs(ids []uuid.UUID) ([]*domain.Plan, error) {
	plans := make([]*domain.Plan, 0, len(ids))
	if len(ids) == 0 {
		return plans, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id[:])
	}
	rows, err := r.client.QueryContext(r.ctx, "mealplan.list_accessible",
		"SELECT id,name,inventory_ids,time_zone FROM meal_plans WHERE id IN ("+placeholders+") ORDER BY id", args...)
	if err != nil {
		return nil, fmt.Errorf("list meal plans: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var name, timeZone string
		var inventories []byte
		if err := rows.Scan(&raw, &name, &inventories, &timeZone); err != nil {
			return nil, err
		}
		id, err := parseBinaryUUID(raw)
		if err != nil {
			return nil, err
		}
		plan, err := restorePlan(id, name, inventories, timeZone)
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}

func (r *planRepository) Update(plan *domain.Plan) error {
	id := plan.ID()
	inventories, err := json.Marshal(plan.InventoryIDs())
	if err != nil {
		return fmt.Errorf("encode meal plan inventories: %w", err)
	}
	result, err := r.client.ExecContext(r.ctx, "mealplan.update",
		"UPDATE meal_plans SET name = ?, inventory_ids = ?, time_zone = ? WHERE id = ?",
		plan.Name(), inventories, plan.TimeZone(), id[:])
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		existing, err := r.GetByID(id)
		if err != nil {
			return err
		}
		if existing == nil {
			return domain.ErrPlanNotFound
		}
	}
	return nil
}
