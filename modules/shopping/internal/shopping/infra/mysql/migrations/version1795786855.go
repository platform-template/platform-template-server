package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1795786855(client mysql.ClientContext) migrator.Migration {
	return &version1795786855{
		client: client,
	}
}

type version1795786855 struct {
	client mysql.ClientContext
}

func (v *version1795786855) Version() int64 {
	return 1795786855
}

func (v *version1795786855) Description() string {
	return "Create shopping lists and memberships"
}

func (v *version1795786855) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(ctx, "shopping.create_lists", `CREATE TABLE IF NOT EXISTS shopping_lists (
 id BINARY(16) NOT NULL PRIMARY KEY,
 name VARCHAR(255) NOT NULL
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
	if err != nil {
		return fmt.Errorf("create shopping lists: %w", err)
	}
	_, err = v.client.ExecContext(ctx, "shopping.create_members", `CREATE TABLE IF NOT EXISTS shopping_list_members (
 list_id BINARY(16) NOT NULL,
 user_id BINARY(16) NOT NULL,
 role ENUM('owner','editor','viewer') NOT NULL,
 granted_by BINARY(16) NOT NULL,
 granted_at DATETIME(6) NOT NULL,
 PRIMARY KEY (list_id, user_id),
 KEY shopping_list_members_user (user_id, list_id),
 CONSTRAINT shopping_list_members_list_fk FOREIGN KEY (list_id) REFERENCES shopping_lists(id)
 ) ENGINE=InnoDB`)
	if err != nil {
		return fmt.Errorf("create shopping list members: %w", err)
	}
	return nil
}
