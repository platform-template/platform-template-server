package migrations

import (
	"context"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796219381(client mysql.ClientContext) migrator.Migration {
	return &version1796219381{
		client: client,
	}
}

type version1796219381 struct {
	client mysql.ClientContext
}

func (v *version1796219381) Version() int64 {
	return 1796219381
}

func (v *version1796219381) Description() string {
	return "Persist originating request ID for registration recovery"
}

func (v *version1796219381) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(ctx, "registration.add_request_id", `
ALTER TABLE registration_transactions
    ADD COLUMN request_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT ''
`)
	return err
}
