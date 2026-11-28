package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1795835301(client mysql.ClientContext) migrator.Migration {
	return &version1795835301{client: client}
}

type version1795835301 struct{ client mysql.ClientContext }

func (*version1795835301) Version() int64      { return 1795835301 }
func (*version1795835301) Description() string { return "Track inventory replenishment for purchases" }
func (v *version1795835301) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(
		ctx,
		"shopping.add_purchase_replenished",
		`ALTER TABLE shopping_purchases ADD COLUMN replenished BOOLEAN NOT NULL DEFAULT FALSE`,
	)
	if err != nil {
		return fmt.Errorf("add purchase replenished: %w", err)
	}
	return nil
}
