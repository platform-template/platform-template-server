package migrations

import (
	"context"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796370000(client mysql.ClientContext) migrator.Migration {
	return &version1796370000{client: client}
}

type version1796370000 struct{ client mysql.ClientContext }

func (v *version1796370000) Version() int64 { return 1796370000 }
func (v *version1796370000) Description() string {
	return "Record subscription creation time for history"
}
func (v *version1796370000) Up(ctx context.Context) error {
	// Historical records have no reliable creation time. Leave it NULL.
	_, err := v.client.ExecContext(ctx, "subscription.history", `
ALTER TABLE subscriptions
ADD COLUMN created_at DATETIME(6) NULL,
ADD INDEX subscription_history (user_id, created_at, id)
`)
	return err
}
