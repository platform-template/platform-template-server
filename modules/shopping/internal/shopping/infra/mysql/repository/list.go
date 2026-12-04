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
	return &listRepository{ctx: ctx, client: client}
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
	return r.get(`SELECT name FROM shopping_lists WHERE id = ?`, listID)
}

func (r *listRepository) get(query string, listID uuid.UUID, args ...any) (*domain.List, error) {
	args = append([]any{listID[:]}, args...)
	var name string
	err := r.client.QueryRowContext(r.ctx, "shopping.list.get", query, args...).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get shopping list: %w", err)
	}
	return domain.NewList(listID, name)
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
		`SELECT id, name FROM shopping_lists WHERE id IN (`+placeholders+`) ORDER BY id`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("list accessible shopping lists: %w", err)
	}
	defer rows.Close()
	plans := make([]*domain.List, 0, len(ids))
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
		plan, err := domain.NewList(id, name)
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
