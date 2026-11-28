package persistence_tests

import (
	"context"
	"errors"
	"testing"
	"uuid"

	accessevents "access/api/events"
	"inventory/internal/inventory/app"
	eventfactory "inventory/internal/inventory/infra/event"
	inventorymysql "inventory/internal/inventory/infra/mysql"
	"inventory/internal/inventory/infra/mysql/migrations"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/go-sdk/pkg/event/outbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"
)

func TestHistoricalOwnersAreBackfilledAtomically(t *testing.T) {
	ctx := t.Context()
	owner := uuid.New()
	inventory, err := newService().CreateOwnedInventory(ctx, owner, "Холодос Величайшего")
	require.NoError(t, err)
	id := inventory.ID()
	all := migrations.Database(client)
	// Replaying the migration simulates data from before Access was introduced.
	require.NoError(t, all[len(all)-1].Up(ctx))

	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(client), inventorymysql.NewRepositoryProvider)
	failure := errors.New("outbox write failed")
	failing := app.NewService(unit, eventfactory.NewDispatcherFactory(
		"inventory",
		event.DispatcherFunc(func(context.Context, event.Envelope) error { return failure }),
	))
	require.ErrorIs(t, failing.BackfillOwnerRegistrations(ctx), failure)
	var pending int
	require.NoError(t, client.QueryRowContext(ctx, "test.pending",
		"SELECT COUNT(*) FROM owner_registration_backfill WHERE resource_id = ?", id[:]).Scan(&pending))
	require.Equal(t, 1, pending)

	dispatcher, _, err := outbox.Decorate(
		event.DispatcherFunc(func(context.Context, event.Envelope) error { return nil }),
		uow.NewLockableUnitOfWork(unit),
		outbox.Config{Transport: "test"},
	)
	require.NoError(t, err)
	service := app.NewService(unit, eventfactory.NewDispatcherFactory("inventory", dispatcher))
	require.NoError(t, service.BackfillOwnerRegistrations(ctx))
	require.NoError(t, service.BackfillOwnerRegistrations(ctx))

	rows, err := client.QueryContext(ctx, "test.registrations", "SELECT payload FROM event_outbox")
	require.NoError(t, err)
	defer rows.Close()
	registrations := 0
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		message, err := event.Unmarshal(raw)
		require.NoError(t, err)
		if message.Type() != "ResourceOwnerRegistrationRequested" {
			continue
		}
		var request accessevents.ResourceOwnerRegistrationRequested
		require.NoError(t, message.UnmarshalPayload(&request))
		if request.GetResourceId() == id.String() {
			require.Equal(t, owner.String(), request.GetOwnerId())
			require.Equal(t, "inventory", request.GetResourceType())
			registrations++
		}
	}
	require.NoError(t, rows.Err())
	require.Equal(t, 1, registrations)
}
