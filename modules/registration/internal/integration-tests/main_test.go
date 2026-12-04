package integration_tests

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/distributed-programming-2026/go-sdk/pkg/event/outbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	_ "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"

	"registration/internal/registration/infra/mysql/migrations"
)

var (
	journalDSN     string
	mysqlContainer *tcmysql.MySQLContainer
)

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) (code int) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	container, err := tcmysql.Run(ctx, "mysql:8.4",
		tcmysql.WithDatabase("registration_test"),
		tcmysql.WithUsername("registration"),
		tcmysql.WithPassword("registration-test"),
	)
	if container != nil {
		defer func() {
			if err := testcontainers.TerminateContainer(container); err != nil {
				fmt.Fprintln(os.Stderr, err)
				code = 1
			}
		}()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	mysqlContainer = container
	journalDSN, err = container.ConnectionString(ctx, "parseTime=true")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := migrateJournal(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}

func migrateJournal(ctx context.Context) (err error) {
	connector := mysql.NewConnector()
	if err := connector.Open(journalDSN, mysql.Config{MaxConnections: 10}); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, connector.Close()) }()
	client := connector.TransactionalClient()
	runner, err := migrator.New(client, slog.Default())
	if err != nil {
		return err
	}
	if err := runner.Migrate(ctx, "registration", migrations.Database(client)...); err != nil {
		return err
	}
	return runner.Migrate(ctx, "event-outbox", outbox.Migrations(client)...)
}

func journalDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("mysql", journalDSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.PingContext(t.Context()))
	return db
}
