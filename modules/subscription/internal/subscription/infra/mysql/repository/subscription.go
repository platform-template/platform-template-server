package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"uuid"

	mysqldriver "github.com/go-sql-driver/mysql"

	"subscription/internal/subscription/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

type subscriptionRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewSubscriptionRepository(ctx context.Context, client mysql.ClientContext) domain.Repository {
	return &subscriptionRepository{
		ctx:    ctx,
		client: client,
	}
}

func (r *subscriptionRepository) Create(s domain.Subscription) (bool, error) {
	modules, err := json.Marshal(s.Modules)
	if err != nil {
		return false, err
	}
	_, err = r.client.ExecContext(r.ctx, "subscription.create", `
INSERT INTO subscriptions (user_id, id, workflow_run_id, status, modules, created_at)
VALUES (?, ?, ?, ?, ?, UTC_TIMESTAMP(6))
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
	query := `SELECT workflow_run_id, status, expires_at, notification_queued, modules, created_at FROM subscriptions WHERE user_id = ? AND id = ?`
	if lock {
		query += " FOR UPDATE"
	}
	s := domain.Subscription{
		Key: key,
	}
	var expiresAt, createdAt sql.NullTime
	var modules []byte
	err := r.client.QueryRowContext(r.ctx, "subscription.find", query, key.UserID.String(), key.ID.String()).
		Scan(&s.WorkflowRunID, &s.Status, &expiresAt, &s.NotificationQueued, &modules, &createdAt)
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
	if createdAt.Valid {
		s.CreatedAt = createdAt.Time.UTC()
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

func (r *subscriptionRepository) List(userID uuid.UUID, limit, offset int) ([]domain.Subscription, error) {
	return r.list("user_id = ?", limit, offset, userID.String())
}

func (r *subscriptionRepository) ListCurrent(userID uuid.UUID, limit, offset int) ([]domain.Subscription, error) {
	return r.list(
		"user_id = ? AND status IN (?, ?, ?, ?, ?)",
		limit,
		offset,
		userID.String(),
		domain.PendingPayment,
		domain.Activating,
		domain.Active,
		domain.Compensating,
		domain.Cancelling,
	)
}

func (r *subscriptionRepository) ListPending(limit, offset int) ([]domain.Subscription, error) {
	return r.list("status = ?", limit, offset, domain.PendingPayment)
}

func (r *subscriptionRepository) list(condition string, limit, offset int, args ...any) ([]domain.Subscription, error) {
	var rows []struct {
		UserID             string        `db:"user_id"`
		ID                 string        `db:"id"`
		Status             domain.Status `db:"status"`
		ExpiresAt          sql.NullTime  `db:"expires_at"`
		CreatedAt          sql.NullTime  `db:"created_at"`
		NotificationQueued bool          `db:"notification_queued"`
		Modules            []byte        `db:"modules"`
	}
	args = append(args, limit, offset)
	query := `SELECT user_id, id, status, expires_at, created_at, notification_queued, modules
FROM subscriptions WHERE ` + condition + `
ORDER BY created_at DESC, id DESC, user_id DESC LIMIT ? OFFSET ?`
	err := r.client.SelectContext(r.ctx, "subscription.list", &rows, query, args...)
	if err != nil {
		return nil, err
	}
	result := make([]domain.Subscription, 0, len(rows))
	for _, row := range rows {
		id, err := uuid.Parse(row.ID)
		if err != nil {
			return nil, err
		}
		userID, err := uuid.Parse(row.UserID)
		if err != nil {
			return nil, err
		}
		record := domain.Subscription{
			Key: domain.Key{
				UserID: userID,
				ID:     id,
			},
			Status:             row.Status,
			NotificationQueued: row.NotificationQueued,
		}
		if row.ExpiresAt.Valid {
			record.ExpiresAt = row.ExpiresAt.Time.UTC()
		}
		if row.CreatedAt.Valid {
			record.CreatedAt = row.CreatedAt.Time.UTC()
		}
		if err := json.Unmarshal(row.Modules, &record.Modules); err != nil {
			return nil, err
		}
		result = append(result, record)
	}
	return result, nil
}
