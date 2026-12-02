package migrations

import (
	"context"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796219345(client mysql.ClientContext) migrator.Migration {
	return &version1796219345{
		client: client,
	}
}

type version1796219345 struct {
	client mysql.ClientContext
}

func (v *version1796219345) Version() int64 {
	return 1796219345
}

func (v *version1796219345) Description() string {
	return "Add originating request ID to audit records"
}

func (v *version1796219345) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(ctx, "audit.add_request_id", `
ALTER TABLE audit_entries
    ADD COLUMN request_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
    ADD INDEX audit_request (request_id, occurred_at DESC, event_id DESC)
`)
	return err
}
