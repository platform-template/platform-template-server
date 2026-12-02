package migrations

import (
	"context"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796222936(client mysql.ClientContext) migrator.Migration {
	return &version1796222936{
		client: client,
	}
}

type version1796222936 struct {
	client mysql.ClientContext
}

func (v *version1796222936) Version() int64 {
	return 1796222936
}

func (v *version1796222936) Description() string {
	return "Persist subscription state and notification delivery"
}

func (v *version1796222936) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(ctx, "subscription.create_subscriptions", `
CREATE TABLE IF NOT EXISTS subscriptions (
    user_id CHAR(36) CHARACTER SET ascii NOT NULL,
    id CHAR(36) CHARACTER SET ascii NOT NULL,
    workflow_run_id VARCHAR(255) CHARACTER SET ascii NOT NULL,
    status VARCHAR(32) CHARACTER SET ascii NOT NULL,
    modules JSON NOT NULL,
    expires_at DATETIME(6) NULL,
    notification_queued BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (user_id, id)
) ENGINE=InnoDB
`)
	return err
}
