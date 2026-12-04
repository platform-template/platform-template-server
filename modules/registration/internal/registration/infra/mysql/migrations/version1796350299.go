package migrations

import (
	"context"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796350299(client mysql.ClientContext) migrator.Migration {
	return &version1796350299{
		client: client,
	}
}

type version1796350299 struct {
	client mysql.ClientContext
}

func (v *version1796350299) Version() int64 {
	return 1796350299
}

func (v *version1796350299) Description() string {
	return "Create registration transaction journal with leases and request ID"
}

func (v *version1796350299) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(ctx, "registration.create_transactions", `
CREATE TABLE IF NOT EXISTS registration_transactions (
    transaction_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL PRIMARY KEY,
    user_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    state VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    lease_owner CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NULL,
    lease_until DATETIME(6) NULL,
    lease_epoch BIGINT UNSIGNED NOT NULL DEFAULT 0,
    request_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
    INDEX idx_registration_state (state),
    INDEX idx_registration_lease (state, lease_until)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
`)
	return err
}
