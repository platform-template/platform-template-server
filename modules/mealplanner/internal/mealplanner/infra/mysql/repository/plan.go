package repository

import (
	"context"
	"database/sql"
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
	return &planRepository{ctx: ctx, client: client}
}

func (r *planRepository) Create(plan *domain.Plan) error {
	id := plan.ID()
	_, err := r.client.ExecContext(r.ctx, "mealplan.create",
		"INSERT INTO meal_plans (id,name) VALUES (?,?)", id[:], plan.Name())
	return err
}

func (r *planRepository) GetByID(planID uuid.UUID) (*domain.Plan, error) {
	var name string
	err := r.client.QueryRowContext(r.ctx, "mealplan.get",
		"SELECT name FROM meal_plans WHERE id = ?", planID[:]).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return domain.NewPlan(planID, name)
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
		"SELECT id,name FROM meal_plans WHERE id IN ("+placeholders+") ORDER BY id", args...)
	if err != nil {
		return nil, fmt.Errorf("list meal plans: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var name string
		if err := rows.Scan(&raw, &name); err != nil {
			return nil, err
		}
		id, err := parseBinaryUUID(raw)
		if err != nil {
			return nil, err
		}
		plan, err := domain.NewPlan(id, name)
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}

func (r *planRepository) Update(plan *domain.Plan) error {
	id := plan.ID()
	result, err := r.client.ExecContext(r.ctx, "mealplan.update",
		"UPDATE meal_plans SET name = ? WHERE id = ?", plan.Name(), id[:])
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
