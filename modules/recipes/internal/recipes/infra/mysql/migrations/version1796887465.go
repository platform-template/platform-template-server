package migrations

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796887465(client mysql.ClientContext) migrator.Migration {
	return &version1796887465{
		client: client,
	}
}

type version1796887465 struct {
	client mysql.ClientContext
}

func (v *version1796887465) Version() int64 {
	return 1796887465
}

func (v *version1796887465) Description() string {
	return "Add ordered preparation steps to recipes"
}

func (v *version1796887465) Up(ctx context.Context) error {
	var exists int
	err := v.client.QueryRowContext(ctx, "recipes.steps.exists", `
		SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = 'recipes' AND column_name = 'steps'
	`).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check recipe steps column: %w", err)
	}
	if exists != 0 {
		return nil
	}
	_, err = v.client.ExecContext(ctx, "recipes.steps.add", `ALTER TABLE recipes ADD COLUMN steps JSON NULL`)
	if err != nil {
		return fmt.Errorf("add recipe steps column: %w", err)
	}
	return nil
}
