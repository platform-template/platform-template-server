package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1795878883(client mysql.ClientContext) migrator.Migration {
	return &version1795878883{
		client: client,
	}
}

type version1795878883 struct {
	client mysql.ClientContext
}

func (v *version1795878883) Version() int64 {
	return 1795878883
}

func (v *version1795878883) Description() string {
	return "Store authoritative allocation shortage"
}

func (v *version1795878883) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(
		ctx,
		"shopping.add_allocation_shortage",
		`ALTER TABLE shopping_demands ADD COLUMN allocation_shortage BIGINT NULL,
		 ADD CHECK (allocation_shortage IS NULL OR allocation_shortage >= 0)`,
	)
	if err != nil {
		return fmt.Errorf("add allocation shortage: %w", err)
	}
	return nil
}
