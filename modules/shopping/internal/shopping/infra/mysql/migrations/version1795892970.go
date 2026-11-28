package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1795892970(client mysql.ClientContext) migrator.Migration {
	return &version1795892970{
		client: client,
	}
}

type version1795892970 struct {
	client mysql.ClientContext
}

func (v *version1795892970) Version() int64 {
	return 1795892970
}

func (v *version1795892970) Description() string {
	return "Persist exact purchase allocation results"
}

func (v *version1795892970) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(ctx, "shopping.purchase_attribution", `
		ALTER TABLE shopping_purchases
		ADD COLUMN allocation_expected BOOLEAN NULL,
		ADD COLUMN reserved_quantity BIGINT NULL,
		ADD COLUMN allocation_version BIGINT UNSIGNED NULL,
		ADD COLUMN reservation_id BINARY(16) NULL,
		ADD UNIQUE KEY shopping_purchase_reservation (reservation_id),
		ADD CONSTRAINT shopping_purchase_attribution CHECK (
			(reserved_quantity IS NULL AND allocation_version IS NULL AND reservation_id IS NULL)
			OR (allocation_expected IS NOT NULL AND allocation_expected = TRUE
				AND reserved_quantity IS NOT NULL AND allocation_version IS NOT NULL
				AND reserved_quantity BETWEEN 0 AND quantity
				AND ((reserved_quantity = 0 AND reservation_id IS NULL)
				OR (reserved_quantity > 0 AND reservation_id IS NOT NULL AND allocation_version > 0)))
		)`)
	if err != nil {
		return fmt.Errorf("add purchase attribution: %w", err)
	}
	return nil
}
