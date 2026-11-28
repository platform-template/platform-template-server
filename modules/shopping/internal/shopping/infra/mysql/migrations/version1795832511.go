package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1795832511(client mysql.ClientContext) migrator.Migration {
	return &version1795832511{
		client: client,
	}
}

type version1795832511 struct {
	client mysql.ClientContext
}

func (v *version1795832511) Version() int64 {
	return 1795832511
}

func (v *version1795832511) Description() string {
	return "Track allocation result versions"
}

func (v *version1795832511) Up(ctx context.Context) error {
	var exists int
	if err := v.client.QueryRowContext(
		ctx,
		"shopping.check_source_allocation_version",
		`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'shopping_source_states' AND column_name = 'allocation_version'`,
	).Scan(&exists); err != nil {
		return fmt.Errorf("check source allocation version: %w", err)
	}
	if exists == 0 {
		if _, err := v.client.ExecContext(
			ctx,
			"shopping.add_source_allocation_version",
			`ALTER TABLE shopping_source_states ADD COLUMN allocation_version BIGINT UNSIGNED NOT NULL DEFAULT 0`,
		); err != nil {
			return fmt.Errorf("add source allocation version: %w", err)
		}
	}
	if err := v.client.QueryRowContext(
		ctx,
		"shopping.check_result_version",
		`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'shopping_allocation_results' AND column_name = 'result_version'`,
	).Scan(&exists); err != nil {
		return fmt.Errorf("check allocation result version: %w", err)
	}
	if exists == 0 {
		if _, err := v.client.ExecContext(
			ctx,
			"shopping.add_result_version",
			`ALTER TABLE shopping_allocation_results ADD COLUMN result_version BIGINT UNSIGNED NOT NULL DEFAULT 1 AFTER revision`,
		); err != nil {
			return fmt.Errorf("add allocation result version: %w", err)
		}
	}
	if err := v.client.QueryRowContext(
		ctx,
		"shopping.check_result_primary_key",
		`SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = 'shopping_allocation_results' AND index_name = 'PRIMARY' AND column_name = 'result_version'`,
	).Scan(&exists); err != nil {
		return fmt.Errorf("check allocation result primary key: %w", err)
	}
	if exists == 0 {
		if _, err := v.client.ExecContext(
			ctx,
			"shopping.extend_result_primary_key",
			`ALTER TABLE shopping_allocation_results DROP PRIMARY KEY, ADD PRIMARY KEY (revision, result_version)`,
		); err != nil {
			return fmt.Errorf("extend allocation result primary key: %w", err)
		}
	}
	return nil
}
