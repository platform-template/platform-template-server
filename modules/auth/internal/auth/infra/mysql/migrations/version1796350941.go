package migrations

import (
	"context"
	"errors"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
)

func Version1796350941(client mysql.ClientContext) migrator.Migration {
	return &version1796350941{
		client: client,
	}
}

type version1796350941 struct {
	client mysql.ClientContext
}

func (v *version1796350941) Version() int64 {
	return 1796350941
}

func (v *version1796350941) Description() string {
	return "Retire empty legacy registration journal after cutover"
}

func (v *version1796350941) Up(ctx context.Context) error {
	var exists bool
	err := v.client.QueryRowContext(ctx, "registration.legacy_exists", `
SELECT EXISTS (
    SELECT 1 FROM information_schema.tables
    WHERE table_schema = DATABASE() AND table_name = 'registration_transactions'
)
`).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check legacy registration journal: %w", err)
	}
	if !exists {
		return nil
	}
	var hasTransactions bool
	err = v.client.QueryRowContext(ctx, "registration.legacy_has_transactions", `
SELECT EXISTS (SELECT 1 FROM registration_transactions)
`).Scan(&hasTransactions)
	if err != nil {
		return fmt.Errorf("check legacy registration transactions: %w", err)
	}
	if hasTransactions {
		return errors.New(
			"legacy registration journal is not empty; complete Registration cutover before starting Auth",
		)
	}

	_, err = v.client.ExecContext(ctx, "registration.retire_empty_legacy", "DROP TABLE registration_transactions")
	return err
}
