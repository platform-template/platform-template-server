package integration_tests

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	auditevents "audit/api/events"
	"registration/internal/registration/app"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/lib/requestid"
	"github.com/stretchr/testify/require"
)

func TestCommittedRegistrationAuditIsAtomic(t *testing.T) {
	ctx := t.Context()
	origin := requestid.New()
	userID := uuid.New()
	journal, leases := newRegistrationJournal(t)
	lease, err := leases.Begin(requestid.With(ctx, origin), uuid.New(), userID, time.Minute)
	require.NoError(t, err)
	require.NoError(t, journal.DecideCommit(ctx, lease))

	db := journalDB(t)
	var before int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM event_outbox").Scan(&before))

	failure := errors.New("injected failure after storing audit")
	failing := journalWithOutbox(t, func(dispatcher event.Dispatcher) event.Dispatcher {
		return event.DispatcherFunc(func(ctx context.Context, envelope event.Envelope) error {
			if err := dispatcher.Dispatch(ctx, envelope); err != nil {
				return err
			}
			return failure
		})
	})
	require.ErrorIs(t, failing.MarkCommitted(ctx, lease), failure)
	transaction, err := journal.Get(ctx, lease.TransactionID)
	require.NoError(t, err)
	require.Equal(t, app.RegistrationCommitDecided, transaction.State)
	var after int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM event_outbox").Scan(&after))
	require.Equal(t, before, after)

	// Recovery starts without the original HTTP context, then restores the
	// persisted request ID and commits journal and audit together.
	require.NoError(t, journal.MarkCommitted(ctx, lease))
	require.ErrorIs(t, journal.MarkCommitted(ctx, lease), app.ErrRegistrationStateConflict)
	transaction, err = journal.Get(ctx, lease.TransactionID)
	require.NoError(t, err)
	require.Equal(t, app.RegistrationCommitted, transaction.State)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM event_outbox").Scan(&after))
	require.Equal(t, before+1, after)

	var raw []byte
	require.NoError(t, db.QueryRowContext(ctx, "SELECT payload FROM event_outbox ORDER BY id DESC LIMIT 1").Scan(&raw))
	envelope, err := event.Unmarshal(raw)
	require.NoError(t, err)
	require.Equal(t, "registration", envelope.Producer())
	require.Equal(t, "AuditRecordRequested", envelope.Type())
	var payload auditevents.AuditRecordRequested
	require.NoError(t, envelope.UnmarshalPayload(&payload))
	require.Equal(t, "user.registered", payload.Action)
	require.Equal(t, userID.String(), payload.ActorId)
	require.Equal(t, userID.String(), payload.TargetId)
	require.Equal(t, origin, payload.RequestId)
}
