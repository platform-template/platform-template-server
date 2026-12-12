package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1797031227(client mysql.ClientContext) migrator.Migration {
	return &version1797031227{
		client: client,
	}
}

type version1797031227 struct {
	client mysql.ClientContext
}

func (v *version1797031227) Version() int64 {
	return 1797031227
}

func (v *version1797031227) Description() string {
	return "Persist meal plan access snapshot version"
}

func (v *version1797031227) Up(ctx context.Context) error {
	var exists int
	err := v.client.QueryRowContext(ctx, "mealplan.access_version.exists",
		`SELECT COUNT(*) FROM information_schema.columns
          WHERE table_schema = DATABASE() AND table_name = 'meal_plans' AND column_name = 'access_version'`,
	).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check meal plan access version: %w", err)
	}
	if exists != 0 {
		return nil
	}
	_, err = v.client.ExecContext(ctx, "mealplan.access_version.add",
		"ALTER TABLE meal_plans ADD COLUMN access_version BIGINT UNSIGNED NOT NULL DEFAULT 1")
	if err != nil {
		return fmt.Errorf("add meal plan access version: %w", err)
	}
	return nil
}
