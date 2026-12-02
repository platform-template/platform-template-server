package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"uuid"

	"authz/internal/authz/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

type entitlementRepository struct {
	ctx    context.Context
	client mysql.ClientContext
}

func NewEntitlementRepository(
	ctx context.Context,
	client mysql.ClientContext,
) domain.EntitlementRepository {
	return &entitlementRepository{ctx: ctx, client: client}
}

func (r *entitlementRepository) Grant(
	user, source uuid.UUID,
	modules []domain.ModuleKey,
	expiresAt, grantedAt time.Time,
) error {
	keys := make([]string, len(modules))
	for i, module := range modules {
		keys[i] = module.String()
	}
	hash := sha256.Sum256(
		[]byte(
			strings.Join(
				keys,
				",",
			) + "|" + expiresAt.UTC().
				Format(time.RFC3339Nano),
		),
	)
	fingerprint := hex.EncodeToString(hash[:])
	_, err := r.client.ExecContext(r.ctx, "authz.entitlement.create", `
INSERT INTO entitlement_sources (user_id, source_id, fingerprint, expires_at, granted_at)
VALUES (?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE source_id = source_id
`, user.String(), source.String(), fingerprint, expiresAt, grantedAt)
	if err != nil {
		return fmt.Errorf("create entitlement source: %w", err)
	}
	var stored string
	var revoked bool
	err = r.client.QueryRowContext(r.ctx, "authz.entitlement.lock", `
SELECT fingerprint, revoked FROM entitlement_sources WHERE user_id = ? AND source_id = ? FOR UPDATE
`, user.String(), source.String()).Scan(&stored, &revoked)
	if err != nil {
		return fmt.Errorf("lock entitlement source: %w", err)
	}
	if revoked || stored != fingerprint {
		return domain.ErrEntitlementConflict
	}
	for _, module := range modules {
		_, err = r.client.ExecContext(r.ctx, "authz.entitlement.grant", `
INSERT INTO entitlement_modules (user_id, source_id, module_key)
VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE module_key = module_key
`, user.String(), source.String(), module.String())
		if err != nil {
			return fmt.Errorf("grant entitlement module: %w", err)
		}
	}
	return nil
}

func (r *entitlementRepository) Revoke(
	user, source uuid.UUID,
	at time.Time,
) error {
	// Keep a tombstone even if a timed-out grant has not committed yet.
	_, err := r.client.ExecContext(r.ctx, "authz.entitlement.revoke", `
INSERT INTO entitlement_sources (user_id, source_id, fingerprint, revoked, granted_at)
VALUES (?, ?, '', TRUE, ?) ON DUPLICATE KEY UPDATE revoked = TRUE
`, user.String(), source.String(), at)
	if err != nil {
		return fmt.Errorf("revoke entitlement source: %w", err)
	}
	return nil
}
