package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	mysqldriver "github.com/go-sql-driver/mysql"

	"subscription/internal/subscription/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

type subscriptionRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewSubscriptionRepository(ctx context.Context, client mysql.ClientContext) domain.Repository {
	return &subscriptionRepository{ctx: ctx, client: client}
}

func (r *subscriptionRepository) Create(s domain.Subscription) (bool, error) {
	modules, err := json.Marshal(s.Modules)
	if err != nil {
		return false, err
	}
	_, err = r.client.ExecContext(r.ctx, "subscription.create", `
INSERT INTO subscriptions (user_id, id, workflow_run_id, status, modules)
VALUES (?, ?, ?, ?, ?)
`, s.Key.UserID.String(), s.Key.ID.String(), s.WorkflowRunID, s.Status, string(modules))
	var mysqlErr *mysqldriver.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return false, nil
	}
	return err == nil, err
}

func (r *subscriptionRepository) Find(key domain.Key) (*domain.Subscription, error) {
	return r.find(key, false)
}

func (r *subscriptionRepository) Lock(key domain.Key) (*domain.Subscription, error) {
	return r.find(key, true)
}

func (r *subscriptionRepository) find(key domain.Key, lock bool) (*domain.Subscription, error) {
	query := `SELECT workflow_run_id, status, expires_at, notification_queued, modules FROM subscriptions WHERE user_id = ? AND id = ?`
	if lock {
		query += " FOR UPDATE"
	}
	s := domain.Subscription{Key: key}
	var expiresAt sql.NullTime
	var modules []byte
	err := r.client.QueryRowContext(r.ctx, "subscription.find", query, key.UserID.String(), key.ID.String()).
		Scan(&s.WorkflowRunID, &s.Status, &expiresAt, &s.NotificationQueued, &modules)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find subscription: %w", err)
	}
	if err := json.Unmarshal(modules, &s.Modules); err != nil {
		return nil, err
	}
	if expiresAt.Valid {
		s.ExpiresAt = expiresAt.Time.UTC()
	}
	return &s, nil
}

func (r *subscriptionRepository) Update(s domain.Subscription) error {
	var expiration any
	if !s.ExpiresAt.IsZero() {
		expiration = s.ExpiresAt
	}
	_, err := r.client.ExecContext(r.ctx, "subscription.update", `
UPDATE subscriptions SET status = ?, expires_at = ?, notification_queued = ?
WHERE user_id = ? AND id = ?
`, s.Status, expiration, s.NotificationQueued, s.Key.UserID.String(), s.Key.ID.String())
	return err
}
