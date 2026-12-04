package integration_tests

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/go-sdk/pkg/event/outbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/distributed-programming-2026/lib/requestid"
	"github.com/stretchr/testify/require"

	"registration/internal/registration/app"
	"registration/internal/registration/infra/mysql/registrationjournal"
)

func newRegistrationJournal(
	t *testing.T,
) (*registrationjournal.RegistrationJournal, *registrationjournal.LeaseStore) {
	t.Helper()

	db := journalDB(t)

	return journalWithOutbox(t, nil), registrationjournal.NewLeaseStore(db)
}

// The actual SDK outbox and journal share a UnitOfWork. The optional test
// decorator can inject an error after the outbox insert.
func journalWithOutbox(
	t *testing.T,
	decorate func(event.Dispatcher) event.Dispatcher,
) *registrationjournal.RegistrationJournal {
	t.Helper()
	connector := mysql.NewConnector()
	require.NoError(t, connector.Open(journalDSN, mysql.Config{MaxConnections: 10}))
	t.Cleanup(func() { require.NoError(t, connector.Close()) })
	client := connector.TransactionalClient()
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(client), func(client mysql.ClientContext) mysql.ClientContext {
		return client
	})
	dispatcher, _, err := outbox.Decorate(
		event.DispatcherFunc(func(context.Context, event.Envelope) error { return nil }),
		uow.NewLockableUnitOfWork(unit),
		outbox.Config{Transport: "test"},
	)
	require.NoError(t, err)
	if decorate != nil {
		dispatcher = decorate(dispatcher)
	}
	return registrationjournal.NewRegistrationJournal(client, unit, dispatcher)
}

func TestRegistrationJournal(t *testing.T) {
	journal, leases := newRegistrationJournal(t)

	t.Run("commit", func(t *testing.T) {
		ctx := t.Context()

		transactionID := uuid.New()
		userID := uuid.New()

		lease, err := leases.Begin(
			ctx, transactionID, userID, time.Minute,
		)
		require.NoError(t, err)

		tx, err := journal.Get(ctx, transactionID)
		require.NoError(t, err)
		require.Equal(t, userID, tx.UserID)
		require.Equal(t, app.RegistrationPreparing, tx.State)

		require.NoError(t, journal.DecideCommit(ctx, lease))

		tx, err = journal.Get(ctx, transactionID)
		require.NoError(t, err)
		require.Equal(t, app.RegistrationCommitDecided, tx.State)

		err = journal.DecideAbort(ctx, lease)
		require.ErrorIs(t, err, app.ErrRegistrationStateConflict)

		require.NoError(t, journal.MarkCommitted(ctx, lease))

		tx, err = journal.Get(ctx, transactionID)
		require.NoError(t, err)
		require.Equal(t, app.RegistrationCommitted, tx.State)

		err = journal.DecideCommit(ctx, lease)
		require.ErrorIs(t, err, app.ErrRegistrationStateConflict)

		err = journal.MarkCommitted(ctx, lease)
		require.ErrorIs(t, err, app.ErrRegistrationStateConflict)
	})

	t.Run("abort", func(t *testing.T) {
		ctx := t.Context()

		transactionID := uuid.New()

		lease, err := leases.Begin(
			ctx, transactionID, uuid.New(), time.Minute,
		)
		require.NoError(t, err)

		require.NoError(t, journal.DecideAbort(ctx, lease))

		err = journal.DecideCommit(ctx, lease)
		require.ErrorIs(t, err, app.ErrRegistrationStateConflict)

		require.NoError(t, journal.MarkAborted(ctx, lease))

		tx, err := journal.Get(ctx, transactionID)
		require.NoError(t, err)
		require.Equal(t, app.RegistrationAborted, tx.State)

		err = journal.MarkAborted(ctx, lease)
		require.ErrorIs(t, err, app.ErrRegistrationStateConflict)
	})

	t.Run("unfinished transaction survives journal recreation", func(t *testing.T) {
		id := requestid.New()
		ctx := requestid.With(t.Context(), id)

		transactionID := uuid.New()
		userID := uuid.New()

		oldLease, err := leases.Begin(
			ctx, transactionID, userID, time.Minute,
		)
		require.NoError(t, err)

		require.NoError(t, journal.DecideCommit(ctx, oldLease))

		recoveredJournal, recoveredLeases := newRegistrationJournal(t)

		pending, err := recoveredJournal.ListPending(t.Context())
		require.NoError(t, err)

		var found bool

		for _, tx := range pending {
			if tx.TransactionID == transactionID {
				found = true
				require.Equal(t, userID, tx.UserID)
				require.Equal(t, id, tx.RequestID)
				require.Equal(t, app.RegistrationCommitDecided, tx.State)
			}
		}

		require.True(
			t,
			found,
			"unfinished transaction must survive journal recreation",
		)

		_, acquired, err := recoveredLeases.Acquire(
			ctx, transactionID, time.Minute,
		)
		require.NoError(t, err)
		require.False(t, acquired)

		released, err := leases.Release(ctx, oldLease)
		require.NoError(t, err)
		require.True(t, released)

		newLease, acquired, err := recoveredLeases.Acquire(
			ctx, transactionID, time.Minute,
		)
		require.NoError(t, err)
		require.True(t, acquired)
		require.Equal(t, oldLease.Epoch+1, newLease.Epoch)

		err = journal.MarkCommitted(ctx, oldLease)
		require.ErrorIs(t, err, app.ErrRegistrationStateConflict)

		require.NoError(t, recoveredJournal.MarkCommitted(ctx, newLease))

		tx, err := journal.Get(ctx, transactionID)
		require.NoError(t, err)
		require.Equal(t, app.RegistrationCommitted, tx.State)
	})

	t.Run("unknown transaction", func(t *testing.T) {
		_, err := journal.Get(t.Context(), uuid.New())
		require.ErrorIs(t, err, app.ErrRegistrationNotFound)
	})
}
