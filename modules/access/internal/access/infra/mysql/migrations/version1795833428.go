package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1795833428(client mysql.ClientContext) migrator.Migration {
	return &version1795833428{
		client: client,
	}
}

type version1795833428 struct {
	client mysql.ClientContext
}

func (v *version1795833428) Version() int64 {
	return 1795833428
}

func (v *version1795833428) Description() string {
	return "Create resource grants"
}

func (v *version1795833428) Up(ctx context.Context) error {
	_, err := v.client.ExecContext(
		ctx,
		"access.create_resource_grants",
		`CREATE TABLE IF NOT EXISTS resource_grants (
 resource_type VARCHAR(32) NOT NULL,
 resource_id BINARY(16) NOT NULL,
 user_id BINARY(16) NOT NULL,
 role VARCHAR(16) NOT NULL,
 granted_by BINARY(16) NOT NULL,
 granted_at DATETIME(6) NOT NULL,
 PRIMARY KEY (resource_type, resource_id, user_id),
 KEY resource_grants_user (user_id, resource_type, resource_id),
 CHECK (resource_type IN ('inventory', 'recipe', 'meal_plan', 'shopping_list')),
 CHECK (role IN ('owner', 'editor', 'viewer'))
 ) ENGINE=InnoDB CHARACTER SET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	)
	if err != nil {
		return fmt.Errorf("create resource grants: %w", err)
	}
	return nil
}
