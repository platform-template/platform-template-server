package mysql_tests

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"
	"uuid"

	"shopping/internal/shopping/app"
	"shopping/internal/shopping/domain"
	eventfactory "shopping/internal/shopping/infra/event"
	shoppingdb "shopping/internal/shopping/infra/mysql"
	"shopping/internal/shopping/infra/mysql/migrations"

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
		tcmysql.WithDatabase("shopping_test"),
		tcmysql.WithUsername("shopping"),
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
	if err := connector.Open(dsn, mysql.Config{
		MaxConnections: 10,
	}); err != nil {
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
		{
			"shopping",
			migrations.Database(testClient),
		},
		{
			"event-outbox",
			outbox.Migrations(testClient),
		},
		{
			"event-inbox",
			inbox.Migrations(testClient),
		},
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
	client     mysql.TransactionalClient
	unit       uow.UnitOfWorkWithRepositoryProvider[*shoppingdb.RepositoryProvider]
	dispatcher event.Dispatcher
	service    *app.Service
	plans      testPlanAccess
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	for _, query := range []string{
		"DELETE FROM event_inbox",
		"DELETE FROM event_outbox",
		"DELETE FROM shopping_list_members",
		"DELETE FROM shopping_plan_members",
		"DELETE FROM shopping_plan_access",
		"DELETE FROM shopping_purchases",
		"DELETE FROM shopping_manual_additions",
		"DELETE FROM shopping_demands",
		"DELETE FROM shopping_source_states",
		"DELETE FROM shopping_allocation_results",
		"DELETE FROM shopping_lists",
	} {
		_, err := testClient.ExecContext(t.Context(), "test.reset", query)
		require.NoError(t, err)
	}
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(testClient), shoppingdb.NewRepositoryProvider)
	dispatcher, _, err := outbox.Decorate(
		event.DispatcherFunc(func(context.Context, event.Envelope) error { return nil }),
		uow.NewLockableUnitOfWork(unit),
		outbox.Config{
			Transport: "test",
		},
	)
	require.NoError(t, err)
	service := app.NewService(unit, eventfactory.NewDispatcherFactory("shopping", dispatcher))

	app.NewProductCheckingService(service, existingProduct{})
	app.NewUserCheckingService(service, existingUser{})
	app.NewInventoryAccessCheckingService(service, allowedInventory{})
	plans := make(testPlanAccess)
	app.NewPlanAccessCheckingService(service, plans)

	return fixture{
		client:     testClient,
		unit:       unit,
		dispatcher: dispatcher,
		service:    service,
		plans:      plans,
	}
}

func (f fixture) createList(t *testing.T, owner uuid.UUID) uuid.UUID {
	t.Helper()
	list, err := f.service.CreateList(t.Context(), owner, "Test list")
	require.NoError(t, err)
	return list.ID()
}

type testPlanAccess map[uuid.UUID]domain.PlanAccessSnapshot

func (p testPlanAccess) GetPlanAccess(_ context.Context, planID uuid.UUID) (domain.PlanAccessSnapshot, error) {
	snapshot, ok := p[planID]
	if !ok {
		return domain.PlanAccessSnapshot{}, domain.ErrAccessDenied
	}
	return snapshot, nil
}

func (f fixture) setPlanAccess(
	planID, ownerID uuid.UUID,
	version uint64,
	members ...domain.PlanAccessMember,
) domain.PlanAccessSnapshot {
	snapshot := domain.PlanAccessSnapshot{
		PlanID:  planID,
		OwnerID: ownerID,
		Version: version,
		Members: append([]domain.PlanAccessMember{
			{
				UserID: ownerID,
				Role:   domain.Owner,
			},
		}, members...),
	}
	f.plans[planID] = snapshot
	return snapshot
}
