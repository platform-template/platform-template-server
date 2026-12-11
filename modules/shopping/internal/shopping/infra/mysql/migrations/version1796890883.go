package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796890883(client mysql.ClientContext) migrator.Migration {
	return &version1796890883{
		client: client,
	}
}

type version1796890883 struct {
	client mysql.ClientContext
}

func (v *version1796890883) Version() int64 {
	return 1796890883
}

func (v *version1796890883) Description() string {
	return "Record manual demand addition operations"
}

func (v *version1796890883) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(
		ctx, "shopping.manual_additions.create", `CREATE TABLE IF NOT EXISTS shopping_manual_additions (
		list_id BINARY(16) NOT NULL,
		actor_id BINARY(16) NOT NULL,
		operation_id BINARY(16) NOT NULL,
		demand_id BINARY(16) NOT NULL,
		product_id BINARY(16) NOT NULL,
		quantity BIGINT NOT NULL,
		PRIMARY KEY (list_id, actor_id, operation_id),
		CHECK (quantity > 0),
		CONSTRAINT shopping_manual_additions_list_fk FOREIGN KEY (list_id) REFERENCES shopping_lists(id),
		CONSTRAINT shopping_manual_additions_demand_fk FOREIGN KEY (demand_id) REFERENCES shopping_demands(id)
	) ENGINE=InnoDB`,
	)
	if err != nil {
		return fmt.Errorf("create manual demand additions: %w", err)
	}
	return nil
}
