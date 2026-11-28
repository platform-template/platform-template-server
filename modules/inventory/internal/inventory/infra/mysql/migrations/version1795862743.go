package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1795862743(client mysql.ClientContext) migrator.Migration {
	return &version1795862743{
		client: client,
	}
}

type version1795862743 struct {
	client mysql.ClientContext
}

func (v *version1795862743) Version() int64 {
	return 1795862743
}

func (v *version1795862743) Description() string {
	return "Queue historical owner registrations"
}

func (v *version1795862743) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(
		ctx,
		"inventory.create_owner_backfill",
		`CREATE TABLE IF NOT EXISTS owner_registration_backfill (
		resource_id BINARY(16) NOT NULL PRIMARY KEY,
		owner_id BINARY(16) NOT NULL
	) ENGINE=InnoDB`,
	)
	if err != nil {
		return fmt.Errorf("create owner registration backfill: %w", err)
	}
	_, err = v.client.ExecContext(
		ctx,
		"inventory.queue_historical_owners",
		`INSERT INTO owner_registration_backfill (resource_id, owner_id)
		 SELECT inventory_id, user_id FROM inventory_owners
		 ON DUPLICATE KEY UPDATE resource_id = owner_registration_backfill.resource_id`,
	)
	if err != nil {
		return fmt.Errorf("queue historical owners: %w", err)
	}
	return nil
}
