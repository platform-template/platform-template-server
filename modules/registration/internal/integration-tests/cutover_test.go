package integration_tests

import (
	"context"
	"database/sql"
	"io"
	"os"
	"testing"
	"time"
	"uuid"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/require"
)

func TestLegacyJournalCutover(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	conf, err := mysqldriver.ParseDSN(journalDSN)
	require.NoError(t, err)
	conf.User = "root"
	conf.DBName = ""
	db, err := sql.Open("mysql", conf.FormatDSN())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	for _, schema := range []string{"auth", "registration"} {
		_, err := db.ExecContext(ctx, "CREATE DATABASE "+schema)
		require.NoError(t, err)
	}
	// The old schema and new schema are layout-compatible. Use the migrated
	// journal as the DDL template, but seed independent historical rows.
	_, err = db.ExecContext(
		ctx,
		"CREATE TABLE auth.registration_transactions LIKE registration_test.registration_transactions",
	)
	require.NoError(t, err)
	_, err = db.ExecContext(
		ctx,
		"CREATE TABLE registration.registration_transactions LIKE auth.registration_transactions",
	)
	require.NoError(t, err)

	txID, userID, ownerID, requestID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	_, err = db.ExecContext(ctx, `
INSERT INTO auth.registration_transactions
    (transaction_id, user_id, state, lease_owner, lease_until, lease_epoch, request_id)
VALUES (?, ?, 'COMMIT_DECIDED', ?, UTC_TIMESTAMP(6), 7, ?)
`, txID.String(), userID.String(), ownerID.String(), requestID.String())
	require.NoError(t, err)

	script, err := os.ReadFile("../../docker/mysql/cutover.sql")
	require.NoError(t, err)
	require.NoError(t, mysqlContainer.CopyToContainer(ctx, script, "/tmp/journal-cutover.sql", 0o600))
	runCutover := func() (int, string) {
		t.Helper()
		code, output, err := mysqlContainer.Exec(ctx, []string{
			"sh", "-c", "MYSQL_PWD=\"$MYSQL_ROOT_PASSWORD\" mysql -uroot < /tmp/journal-cutover.sql",
		})
		require.NoError(t, err)
		body, err := io.ReadAll(output)
		require.NoError(t, err)
		return code, string(body)
	}

	code, output := runCutover()
	require.Zero(t, code, output)

	var id, state, owner, request string
	var epoch uint64
	require.NoError(t, db.QueryRowContext(ctx, `
SELECT user_id, state, lease_owner, lease_epoch, request_id
FROM registration.registration_transactions WHERE transaction_id = ?
`, txID.String()).Scan(&id, &state, &owner, &epoch, &request))
	require.Equal(t, userID.String(), id)
	require.Equal(t, "COMMIT_DECIDED", state)
	require.Equal(t, ownerID.String(), owner)
	require.EqualValues(t, 7, epoch)
	require.Equal(t, requestID.String(), request)

	var oldTables int
	require.NoError(t, db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM information_schema.tables
WHERE table_schema = 'auth' AND table_name = 'registration_transactions'
`).Scan(&oldTables))
	require.Zero(t, oldTables)

	code, output = runCutover()
	require.Zero(t, code, output)

	// A restarted legacy coordinator must not be silently accepted.
	_, err = db.ExecContext(
		ctx,
		"CREATE TABLE auth.registration_transactions LIKE registration.registration_transactions",
	)
	require.NoError(t, err)
	_, err = db.ExecContext(
		ctx,
		"INSERT INTO auth.registration_transactions SELECT * FROM registration.registration_transactions",
	)
	require.NoError(t, err)
	code, output = runCutover()
	require.NotZero(t, code)
	require.Contains(t, output, "Legacy Auth journal has new transactions after cutover")
}
