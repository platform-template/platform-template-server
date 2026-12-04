package mysql_tests

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"
	"uuid"

	"mealplanner/internal/mealplanner/app"
	eventfactory "mealplanner/internal/mealplanner/infra/event"
	mealdb "mealplanner/internal/mealplanner/infra/mysql"
	"mealplanner/internal/mealplanner/infra/mysql/migrations"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/go-sdk/pkg/event/inbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/event/outbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"
)

var testClient mysql.TransactionalClient

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) (exitCode int) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	container, err := tcmysql.Run(
		ctx,
		"mysql:8.4",
		tcmysql.WithDatabase("mealplanner_test"),
		tcmysql.WithUsername("mealplanner"),
		tcmysql.WithPassword("test-password"),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		if err := container.Terminate(context.Background()); err != nil {
			fmt.Fprintln(os.Stderr, err)
			exitCode = 1
		}
	}()
	dsn, err := container.ConnectionString(ctx, "parseTime=true")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	connector := mysql.NewConnector()
	if err := connector.Open(dsn, mysql.Config{MaxConnections: 10}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		if err := connector.Close(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			exitCode = 1
		}
	}()
	testClient = connector.TransactionalClient()
	runner, err := migrator.New(testClient, slog.Default())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, migration := range []struct {
		name string
		all  []migrator.Migration
	}{
		{"mealplanner", migrations.Database(testClient)},
		{"event-outbox", outbox.Migrations(testClient)},
		{"event-inbox", inbox.Migrations(testClient)},
	} {
		if err := runner.Migrate(ctx, migration.name, migration.all...); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	cancel()
	return m.Run()
}

type fixture struct {
	client  mysql.TransactionalClient
	unit    uow.UnitOfWorkWithRepositoryProvider[*mealdb.RepositoryProvider]
	service *app.Service
}

// Cases share a container but never data. These integration tests run serially.
func newFixture(t *testing.T) fixture {
	t.Helper()
	for _, query := range []string{
		"DELETE FROM event_inbox",
		"DELETE FROM event_outbox",
		"DELETE FROM owner_registration_backfill",
		"DELETE FROM meal_items",
		"DELETE FROM meal_plans",
	} {
		_, err := testClient.ExecContext(t.Context(), "test.reset", query)
		require.NoError(t, err)
	}
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(testClient), mealdb.NewRepositoryProvider)
	dispatcher, _, err := outbox.Decorate(
		event.DispatcherFunc(func(context.Context, event.Envelope) error { return nil }),
		uow.NewLockableUnitOfWork(unit),
		outbox.Config{Transport: "test"},
	)
	require.NoError(t, err)
	service := app.NewService(unit, eventfactory.NewDispatcherFactory("mealplanner", dispatcher))

	return fixture{client: testClient, unit: unit, service: service}
}

func (f fixture) createPlan(t *testing.T, owner uuid.UUID) uuid.UUID {
	t.Helper()
	plan, err := f.service.CreatePlan(t.Context(), owner, "Test plan")
	require.NoError(t, err)
	return plan.ID()
}
