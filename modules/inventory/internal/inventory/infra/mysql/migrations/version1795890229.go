package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1795890229(client mysql.ClientContext) migrator.Migration {
	return &version1795890229{
		client: client,
	}
}

type version1795890229 struct {
	client mysql.ClientContext
}

func (v *version1795890229) Version() int64 {
	return 1795890229
}

func (v *version1795890229) Description() string {
	return "Bind replenishment operations to meal purchase source"
}

func (v *version1795890229) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(ctx, "stock.create_purchase_sources", `
		CREATE TABLE IF NOT EXISTS meal_purchase_sources (
		operation_id BINARY(16) PRIMARY KEY,
		demand_id BINARY(16) NOT NULL,
		list_id BINARY(16) NOT NULL,
		plan_id BINARY(16) NOT NULL,
		item_id BINARY(16) NOT NULL,
		revision BINARY(16) NOT NULL,
		resolved BOOLEAN NOT NULL DEFAULT FALSE,
		reserved_quantity BIGINT NOT NULL DEFAULT 0,
		result_version BIGINT UNSIGNED NOT NULL DEFAULT 0,
		reservation_id BINARY(16) NULL,
		FOREIGN KEY (operation_id) REFERENCES stock_replenishment_operations(id),
		CHECK (reserved_quantity >= 0)
	) ENGINE=InnoDB`)
	if err != nil {
		return fmt.Errorf("create meal purchase sources: %w", err)
	}
	return nil
}
