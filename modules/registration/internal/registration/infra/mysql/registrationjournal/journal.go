package registrationjournal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"uuid"

	auditevents "audit/api/events"
	"registration/internal/registration/app"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	domainevent "github.com/distributed-programming-2026/lib/event"
	"github.com/distributed-programming-2026/lib/requestid"
)

type RegistrationJournal struct {
	client     mysql.ClientContext
	unit       uow.UnitOfWork
	dispatcher event.Dispatcher
}

var _ app.RegistrationJournal = (*RegistrationJournal)(nil)

func NewRegistrationJournal(
	client mysql.ClientContext,
	unit uow.UnitOfWork,
	dispatcher event.Dispatcher,
) *RegistrationJournal {
	return &RegistrationJournal{client: client, unit: unit, dispatcher: dispatcher}
}

func (j *RegistrationJournal) DecideCommit(
	ctx context.Context,
	lease app.RegistrationLease,
) error {
	return transitionOwned(
		ctx, j.client, lease,
		app.RegistrationPreparing,
		app.RegistrationCommitDecided,
	)
}

func (j *RegistrationJournal) DecideAbort(
	ctx context.Context,
	lease app.RegistrationLease,
) error {
	return transitionOwned(
		ctx, j.client, lease,
		app.RegistrationPreparing,
		app.RegistrationAbortDecided,
	)
}

func (j *RegistrationJournal) MarkCommitted(
	ctx context.Context,
	lease app.RegistrationLease,
) error {
	transaction, err := j.Get(ctx, lease.TransactionID)
	if err != nil {
		return err
	}
	// Restore the originating request ID before opening the UOW. Outbox
	// must receive the very same context to join this transaction.
	ctx = requestid.With(ctx, transaction.RequestID)
	return j.unit.ExecuteWithClientContext(ctx, func(client mysql.ClientContext) error {
		if err := transitionOwned(
			ctx,
			client,
			lease,
			app.RegistrationCommitDecided,
			app.RegistrationCommitted,
		); err != nil {
			return err
		}
		return domainevent.NewDispatcherProxy(ctx, "registration", j.dispatcher).
			Dispatch(&auditevents.AuditRecordRequested{
				ActorId:    transaction.UserID.String(),
				Action:     "user.registered",
				TargetType: "user",
				TargetId:   transaction.UserID.String(),
			})
	})
}

func (j *RegistrationJournal) MarkAborted(
	ctx context.Context,
	lease app.RegistrationLease,
) error {
	return transitionOwned(
		ctx, j.client, lease,
		app.RegistrationAbortDecided,
		app.RegistrationAborted,
	)
}

func (j *RegistrationJournal) Get(
	ctx context.Context,
	transactionID uuid.UUID,
) (app.RegistrationTransaction, error) {
	var userIDString, state, requestID string

	err := j.client.QueryRowContext(ctx, "registration.get", `
SELECT user_id, state, request_id
FROM registration_transactions
WHERE transaction_id = ?
`, transactionID.String()).Scan(&userIDString, &state, &requestID)

	if errors.Is(err, sql.ErrNoRows) {
		return app.RegistrationTransaction{}, app.ErrRegistrationNotFound
	}
	if err != nil {
		return app.RegistrationTransaction{},
			fmt.Errorf("registration journal: get: %w", err)
	}

	userID, err := uuid.Parse(userIDString)
	if err != nil {
		return app.RegistrationTransaction{},
			fmt.Errorf("registration journal: parse user ID: %w", err)
	}

	return app.RegistrationTransaction{
		TransactionID: transactionID,
		UserID:        userID,
		State:         app.RegistrationState(state),
		RequestID:     requestID,
	}, nil
}

func (j *RegistrationJournal) ListPending(
	ctx context.Context,
) ([]app.RegistrationTransaction, error) {
	rows, err := j.client.QueryContext(ctx, "registration.list_pending", `
SELECT transaction_id, user_id, state, request_id
FROM registration_transactions
WHERE state IN (?, ?, ?)
ORDER BY created_at, transaction_id
`,
		string(app.RegistrationPreparing),
		string(app.RegistrationCommitDecided),
		string(app.RegistrationAbortDecided),
	)
	if err != nil {
		return nil, fmt.Errorf("registration journal: list pending: %w", err)
	}
	defer rows.Close()

	var transactions []app.RegistrationTransaction

	for rows.Next() {
		var transactionIDString, userIDString, state, requestID string

		if err := rows.Scan(
			&transactionIDString,
			&userIDString,
			&state,
			&requestID,
		); err != nil {
			return nil, fmt.Errorf("registration journal: scan: %w", err)
		}

		transactionID, err := uuid.Parse(transactionIDString)
		if err != nil {
			return nil, fmt.Errorf("registration journal: parse transaction ID: %w", err)
		}

		userID, err := uuid.Parse(userIDString)
		if err != nil {
			return nil, fmt.Errorf("registration journal: parse user ID: %w", err)
		}

		transactions = append(transactions, app.RegistrationTransaction{
			TransactionID: transactionID,
			UserID:        userID,
			State:         app.RegistrationState(state),
			RequestID:     requestID,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("registration journal: iterate: %w", err)
	}

	return transactions, nil
}

func transitionOwned(
	ctx context.Context,
	client mysql.ClientContext,
	lease app.RegistrationLease,
	from, to app.RegistrationState,
) error {
	result, err := client.ExecContext(ctx, "registration.transition", `
UPDATE registration_transactions
SET state = ?
WHERE transaction_id = ?
  AND state = ?
  AND lease_owner = ?
  AND lease_epoch = ?
  AND lease_until > UTC_TIMESTAMP(6)
`,
		string(to),
		lease.TransactionID.String(),
		string(from),
		lease.OwnerID.String(),
		lease.Epoch,
	)
	if err != nil {
		return fmt.Errorf(
			"transition registration %s from %s to %s: %w",
			lease.TransactionID, from, to, err,
		)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("registration transition rows affected: %w", err)
	}
	if affected != 1 {
		return app.ErrRegistrationStateConflict
	}

	return nil
}
