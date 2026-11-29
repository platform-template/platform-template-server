package persistence_tests

import (
	"context"
	"errors"
	"testing"
	"uuid"

	accessevents "access/api/events"
	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"
	eventfactory "mealplanner/internal/mealplanner/infra/event"
	mealdb "mealplanner/internal/mealplanner/infra/mysql"
	"mealplanner/internal/mealplanner/infra/mysql/migrations"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/go-sdk/pkg/event/outbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"
)

func testHistoricalOwnerBackfill(
	ctx context.Context,
	t *testing.T,
	client mysql.TransactionalClient,
	unit uow.UnitOfWorkWithRepositoryProvider[*mealdb.RepositoryProvider],
) {
	t.Helper()
	owners := map[string]string{}
	for range 2 {
		id, owner := uuid.New(), uuid.New()
		plan, err := domain.NewPlan(id, owner, "Historical plan")
		require.NoError(t, err)
		require.NoError(t, unit.ExecuteWithRepositoryProvider(ctx, func(p *mealdb.RepositoryProvider) error {
			return p.Plan(ctx).Create(plan)
		}))
		owners[id.String()] = owner.String()
	}
	// Replay the historical migration after inserting legacy resources.
	require.NoError(t, migrations.Version1795862749(client).Up(ctx))

	dispatcher, _, err := outbox.Decorate(
		event.DispatcherFunc(func(context.Context, event.Envelope) error { return nil }),
		uow.NewLockableUnitOfWork(unit),
		outbox.Config{Transport: "test"},
	)
	require.NoError(t, err)
	failure := errors.New("second outbox write failed")
	calls := 0
	failing := app.NewService(unit, eventfactory.NewDispatcherFactory(
		"mealplanner", event.DispatcherFunc(func(ctx context.Context, envelope event.Envelope) error {
			calls++
			if calls == 2 {
				return failure
			}
			return dispatcher.Dispatch(ctx, envelope)
		}),
	))

	var pendingBefore, outboxBefore int
	require.NoError(t, client.QueryRowContext(ctx, "test.pending",
		"SELECT COUNT(*) FROM owner_registration_backfill").Scan(&pendingBefore))
	require.GreaterOrEqual(t, pendingBefore, 2)
	require.NoError(t, client.QueryRowContext(ctx, "test.outbox",
		"SELECT COUNT(*) FROM event_outbox").Scan(&outboxBefore))

	require.ErrorIs(t, failing.BackfillOwnerRegistrations(ctx), failure)
	require.Equal(t, 2, calls)
	var pending, messages int
	require.NoError(t, client.QueryRowContext(ctx, "test.pending",
		"SELECT COUNT(*) FROM owner_registration_backfill").Scan(&pending))
	require.Equal(t, pendingBefore, pending)
	require.NoError(t, client.QueryRowContext(ctx, "test.outbox",
		"SELECT COUNT(*) FROM event_outbox").Scan(&messages))
	require.Equal(t, outboxBefore, messages)

	service := app.NewService(unit, eventfactory.NewDispatcherFactory("mealplanner", dispatcher))
	require.NoError(t, service.BackfillOwnerRegistrations(ctx))
	require.NoError(t, service.BackfillOwnerRegistrations(ctx))
	require.NoError(t, client.QueryRowContext(ctx, "test.pending",
		"SELECT COUNT(*) FROM owner_registration_backfill").Scan(&pending))
	require.Zero(t, pending)

	rows, err := client.QueryContext(ctx, "test.registrations", "SELECT payload FROM event_outbox")
	require.NoError(t, err)
	defer rows.Close()
	seen := map[string]int{}
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		envelope, err := event.Unmarshal(raw)
		require.NoError(t, err)
		if envelope.Type() != "ResourceOwnerRegistrationRequested" {
			continue
		}
		var request accessevents.ResourceOwnerRegistrationRequested
		require.NoError(t, envelope.UnmarshalPayload(&request))
		if owner, ok := owners[request.GetResourceId()]; ok {
			require.Equal(t, owner, request.GetOwnerId())
			require.Equal(t, "meal_plan", request.GetResourceType())
			seen[request.GetResourceId()]++
		}
	}
	require.NoError(t, rows.Err())
	for id := range owners {
		require.Equal(t, 1, seen[id])
	}
}
