package integration_tests

import (
	"context"
	"testing"
	"time"

	"auth/internal/auth/infra/mysql/migrations"

	"github.com/stretchr/testify/require"
)

func TestLegacyJournalRetirementRejectsUnmigratedTransactions(t *testing.T) {
	ctx := t.Context()
	client := testEnv.connector.TransactionalClient()

	var exists bool
	require.NoError(t, client.QueryRowContext(ctx, "test.legacy_absent", `
SELECT EXISTS (
    SELECT 1 FROM information_schema.tables
    WHERE table_schema = DATABASE() AND table_name = 'registration_transactions'
)
`).Scan(&exists))
	require.False(t, exists)

	require.NoError(t, migrations.Version1793996247(client).Up(ctx))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := client.ExecContext(
			ctx,
			"test.drop_legacy_fixture",
			"DROP TABLE IF EXISTS registration_transactions",
		)
		require.NoError(t, err)
	})
	_, err := client.ExecContext(ctx, "test.legacy_insert", `
INSERT INTO registration_transactions (transaction_id, user_id, state)
VALUES (UUID(), UUID(), 'COMMIT_DECIDED')
`)
	require.NoError(t, err)

	err = migrations.Version1796350941(client).Up(ctx)
	require.ErrorContains(t, err, "legacy registration journal is not empty")

	var count int
	require.NoError(t, client.QueryRowContext(ctx, "test.legacy_count",
		"SELECT COUNT(*) FROM registration_transactions").Scan(&count))
	require.Equal(t, 1, count)
}
