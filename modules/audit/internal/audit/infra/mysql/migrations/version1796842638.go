package migrations

import (
	"context"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796842638(client mysql.ClientContext) migrator.Migration {
	return &version1796842638{
		client: client,
	}
}

type version1796842638 struct {
	client mysql.ClientContext
}

func (v *version1796842638) Version() int64 {
	return 1796842638
}

func (v *version1796842638) Description() string {
	return "Support opaque request IDs in audit records"
}

func (v *version1796842638) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(ctx, "audit.widen_request_id", `
ALTER TABLE audit_entries
    MODIFY COLUMN request_id VARCHAR(255) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT ''
`)
	return err
}
