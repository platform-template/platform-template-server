package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796986743(client mysql.ClientContext) migrator.Migration {
	return &version1796986743{
		client: client,
	}
}

type version1796986743 struct {
	client mysql.ClientContext
}

func (v *version1796986743) Version() int64 {
	return 1796986743
}

func (v *version1796986743) Description() string {
	return "Persist meal plan settings"
}

func (v *version1796986743) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(ctx, "mealplan.add_settings", `ALTER TABLE meal_plans
		ADD COLUMN inventory_ids JSON NOT NULL DEFAULT (JSON_ARRAY()),
		ADD COLUMN time_zone VARCHAR(255) NOT NULL DEFAULT 'UTC'`)
	if err != nil {
		return fmt.Errorf("add meal plan settings: %w", err)
	}
	return nil
}
