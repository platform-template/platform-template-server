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
	return "Link shopping lists to meal plan weeks"
}

func (v *version1796986743) Up(ctx context.Context) error {
	var exists int
	err := v.client.QueryRowContext(
		ctx, "shopping.weekly_link.exists",
		`SELECT COUNT(*) FROM information_schema.columns
		 WHERE table_schema = DATABASE() AND table_name = 'shopping_lists' AND column_name = 'weekly_plan_id'`,
	).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check weekly list columns: %w", err)
	}
	if exists != 0 {
		return nil
	}

	// MySQL 8 applies this single DDL statement atomically. Existing manual lists retain NULL links.
	_, err = v.client.ExecContext(
		ctx, "shopping.weekly_link.add",
		`ALTER TABLE shopping_lists
		 ADD COLUMN weekly_plan_id BINARY(16) NULL,
		 ADD COLUMN week_start DATE NULL,
		 ADD UNIQUE KEY shopping_list_plan_week (weekly_plan_id, week_start),
		 ADD CONSTRAINT shopping_list_weekly_link CHECK (
		    (weekly_plan_id IS NULL AND week_start IS NULL)
		    OR (weekly_plan_id IS NOT NULL AND week_start IS NOT NULL)
		 )`,
	)
	if err != nil {
		return fmt.Errorf("add weekly list link: %w", err)
	}
	return nil
}
