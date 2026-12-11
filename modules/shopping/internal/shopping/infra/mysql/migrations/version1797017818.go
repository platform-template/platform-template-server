package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1797017818(client mysql.ClientContext) migrator.Migration {
	return &version1797017818{
		client: client,
	}
}

type version1797017818 struct {
	client mysql.ClientContext
}

func (v *version1797017818) Version() int64 {
	return 1797017818
}

func (v *version1797017818) Description() string {
	return "Support deferred weekly shortage sources"
}

func (v *version1797017818) Up(ctx context.Context) error {
	var exists int
	err := v.client.QueryRowContext(
		ctx, "shopping.weekly_source.exists",
		`SELECT COUNT(*) FROM information_schema.columns
		 WHERE table_schema = DATABASE() AND table_name = 'shopping_source_states' AND column_name = 'week_start'`,
	).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check weekly source columns: %w", err)
	}
	if exists != 0 {
		return nil
	}
	_, err = v.client.ExecContext(
		ctx, "shopping.weekly_source.add",
		`ALTER TABLE shopping_source_states
		 MODIFY COLUMN list_id BINARY(16) NULL,
		 ADD COLUMN week_start DATE NULL,
		 ADD COLUMN rejected BOOLEAN NOT NULL DEFAULT FALSE,
		 ADD CONSTRAINT shopping_source_route CHECK (
		    (week_start IS NULL AND list_id IS NOT NULL AND NOT rejected)
		    OR (week_start IS NOT NULL AND (NOT rejected OR list_id IS NULL))
		 )`,
	)
	if err != nil {
		return fmt.Errorf("add weekly source route: %w", err)
	}
	return nil
}
