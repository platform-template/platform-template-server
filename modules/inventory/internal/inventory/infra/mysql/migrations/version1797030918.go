package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1797030918(client mysql.ClientContext) migrator.Migration {
	return &version1797030918{
		client: client,
	}
}

type version1797030918 struct {
	client mysql.ClientContext
}

func (v *version1797030918) Version() int64 {
	return 1797030918
}

func (v *version1797030918) Description() string {
	return "Create inherited meal plan inventory grants"
}

func (v *version1797030918) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(
		ctx, "inventory.create_plan_access_versions",
		`CREATE TABLE IF NOT EXISTS inventory_plan_access_versions (
		plan_id BINARY(16) NOT NULL PRIMARY KEY,
		version BIGINT UNSIGNED NOT NULL
	) ENGINE=InnoDB`,
	)
	if err != nil {
		return fmt.Errorf("create inventory plan access versions: %w", err)
	}
	_, err = v.client.ExecContext(
		ctx, "inventory.create_plan_members",
		`CREATE TABLE IF NOT EXISTS inventory_plan_members (
		plan_id BINARY(16) NOT NULL,
		inventory_id BINARY(16) NOT NULL,
		user_id BINARY(16) NOT NULL,
		role ENUM('editor','viewer') NOT NULL,
		plan_owner BOOLEAN NOT NULL,
		granted_by BINARY(16) NOT NULL,
		granted_at DATETIME(6) NOT NULL,
		PRIMARY KEY (plan_id, inventory_id, user_id),
		KEY inventory_plan_members_resource (inventory_id, user_id),
		KEY inventory_plan_members_user (user_id, inventory_id),
		KEY inventory_plan_members_authorizer (inventory_id, granted_by),
		CONSTRAINT inventory_plan_members_inventory_fk FOREIGN KEY (inventory_id) REFERENCES inventories(id),
		CONSTRAINT inventory_plan_members_version_fk FOREIGN KEY (plan_id) REFERENCES inventory_plan_access_versions(plan_id)
	) ENGINE=InnoDB`,
	)
	if err != nil {
		return fmt.Errorf("create inventory plan members: %w", err)
	}
	return nil
}
