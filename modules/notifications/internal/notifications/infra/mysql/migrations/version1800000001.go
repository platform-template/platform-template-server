package migrations

import (
	"context"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1800000001(client mysql.ClientContext) migrator.Migration {
	return &version1800000001{
		client: client,
	}
}

type version1800000001 struct {
	client mysql.ClientContext
}

func (v *version1800000001) Version() int64 {
	return 1800000001
}

func (v *version1800000001) Description() string {
	return "Support notification dismissal"
}

func (v *version1800000001) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(ctx, "notifications.add_deleted_at", `ALTER TABLE notifications
ADD COLUMN deleted_at DATETIME(6) NULL,
DROP INDEX notifications_user_created,
DROP INDEX notifications_user_unread,
ADD KEY notifications_user_created (user_id, deleted_at, created_at DESC, id DESC),
ADD KEY notifications_user_unread (user_id, deleted_at, read_at, created_at DESC, id DESC)`)
	return err
}
