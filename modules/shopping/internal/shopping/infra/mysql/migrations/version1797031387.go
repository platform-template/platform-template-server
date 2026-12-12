package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1797031387(client mysql.ClientContext) migrator.Migration {
	return &version1797031387{
		client: client,
	}
}

type version1797031387 struct {
	client mysql.ClientContext
}

func (v *version1797031387) Version() int64 {
	return 1797031387
}

func (v *version1797031387) Description() string {
	return "Create weekly plan access projection"
}

func (v *version1797031387) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(
		ctx, "shopping.create_plan_access",
		`CREATE TABLE IF NOT EXISTS shopping_plan_access (
			plan_id BINARY(16) NOT NULL PRIMARY KEY,
			version BIGINT UNSIGNED NOT NULL,
			owner_id BINARY(16) NOT NULL,
			updated_at DATETIME(6) NOT NULL
		) ENGINE=InnoDB`,
	)
	if err != nil {
		return fmt.Errorf("create shopping plan access: %w", err)
	}
	_, err = v.client.ExecContext(
		ctx, "shopping.create_plan_members",
		`CREATE TABLE IF NOT EXISTS shopping_plan_members (
			plan_id BINARY(16) NOT NULL,
			user_id BINARY(16) NOT NULL,
			role ENUM('owner','editor','viewer') NOT NULL,
			PRIMARY KEY (plan_id,user_id),
			KEY shopping_plan_members_user (user_id,plan_id),
			CONSTRAINT shopping_plan_members_plan_fk FOREIGN KEY (plan_id) REFERENCES shopping_plan_access(plan_id)
		) ENGINE=InnoDB`,
	)
	if err != nil {
		return fmt.Errorf("create shopping plan members: %w", err)
	}
	return nil
}
