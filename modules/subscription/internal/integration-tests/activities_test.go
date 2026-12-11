package integration_tests

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"subscription/internal/subscription/app"
	"subscription/internal/subscription/domain"
	eventinfra "subscription/internal/subscription/infra/event"
	subscriptiondb "subscription/internal/subscription/infra/mysql"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/go-sdk/pkg/event/outbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"
)

func TestSubscriptionActivitiesCommitAndReplay(t *testing.T) {
	ctx := t.Context()
	client := testEnv.connector.TransactionalClient()
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(client), subscriptiondb.NewRepositoryProvider)
	dispatcher, _, err := outbox.Decorate(
		event.DispatcherFunc(func(context.Context, event.Envelope) error { return nil }),
		uow.NewLockableUnitOfWork(unit),
		outbox.Config{
			Transport: "activity-test",
		},
	)
	require.NoError(t, err)
	store := app.NewService(unit, eventinfra.NewDispatcherFactory(moduleID, dispatcher))
	activities := app.NewActivities(store, nil)
	input := app.CreateInput{
		WorkflowInput: app.WorkflowInput{
			Key: domain.Key{
				UserID: uuid.New(),
				ID:     uuid.New(),
			},
			RequestID: uuid.New().String(),
			Modules:   domain.PlanModules(),
		},
		RunID: "first-run",
	}
	owns, err := activities.Create(ctx, input)
	require.NoError(t, err)
	require.True(t, owns)
	owns, err = activities.Create(ctx, input)
	require.NoError(t, err)
	require.True(t, owns)
	other := input
	other.RunID = "other-run"
	owns, err = activities.Create(ctx, other)
	require.NoError(t, err)
	require.False(t, owns)

	change := app.TransitionInput{
		Key:       input.Key,
		RunID:     input.RunID,
		ActorID:   input.Key.UserID,
		RequestID: uuid.New().String(),
		Status:    domain.Activating,
		ExpiresAt: time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond),
	}
	require.NoError(t, activities.Transition(ctx, change))
	require.NoError(t, activities.Transition(ctx, change))
	change.Status = domain.Active
	require.NoError(t, activities.Transition(ctx, change))

	failing := app.NewActivities(app.NewService(unit, eventinfra.NewDispatcherFactory(moduleID,
		event.DispatcherFunc(func(context.Context, event.Envelope) error {
			return errors.New("outbox unavailable")
		}))), nil)
	require.Error(t, failing.Notify(ctx, change))
	record, err := store.FindSubscription(ctx, input.Key)
	require.NoError(t, err)
	require.Equal(t, domain.Active, record.Status)
	require.False(t, record.NotificationQueued)

	require.NoError(t, activities.Notify(ctx, change))
	require.NoError(t, activities.Notify(ctx, change))
	record, err = store.FindSubscription(ctx, input.Key)
	require.NoError(t, err)
	require.True(t, record.NotificationQueued)
	require.Equal(t, change.ExpiresAt, record.ExpiresAt)
	require.Equal(t, input.Modules, record.Modules)
	var rows []struct {
		Payload []byte `db:"payload"`
	}
	require.NoError(t, client.SelectContext(ctx, "test.subscription.outbox", &rows,
		"SELECT payload FROM event_outbox WHERE transport = ?", "activity-test"))

	require.Len(t, rows, 4)
}

func TestSubscriptionHistoryIsScopedToOwner(t *testing.T) {
	ctx := t.Context()
	client := testEnv.connector.TransactionalClient()
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(client), subscriptiondb.NewRepositoryProvider)
	store := app.NewService(unit, nil)
	owner := uuid.New()
	first := domain.Key{
		UserID: owner,
		ID:     uuid.New(),
	}
	second := domain.Key{
		UserID: owner,
		ID:     uuid.New(),
	}
	other := domain.Key{
		UserID: uuid.New(),
		ID:     uuid.New(),
	}
	for _, key := range []domain.Key{first, second, other} {
		record, err := domain.NewSubscription(key, "run", domain.PlanModules())
		require.NoError(t, err)
		require.NoError(t, unit.ExecuteWithRepositoryProvider(ctx, func(p *subscriptiondb.RepositoryProvider) error {
			_, err := p.Subscription(ctx).Create(record)
			return err
		}))
	}
	svc := app.NewSubscriptionService(store, nil, time.Minute, time.Hour)
	history, err := svc.List(ctx, owner, 100, 0)
	require.NoError(t, err)
	require.Len(t, history.Subscriptions, 2)
	require.EqualValues(t, 3600, history.TermSeconds)
	ids := make([]uuid.UUID, 0, 2)
	for _, item := range history.Subscriptions {
		require.Equal(t, owner, item.Key.UserID)
		require.False(t, item.CreatedAt.IsZero())
		ids = append(ids, item.Key.ID)
	}
	require.ElementsMatch(t, []uuid.UUID{first.ID, second.ID}, ids)
	page, err := svc.List(ctx, owner, 1, 1)
	require.NoError(t, err)
	require.Len(t, page.Subscriptions, 1)
	require.Equal(t, history.Subscriptions[1].Key, page.Subscriptions[0].Key)
}

func TestPendingAndCurrentSubscriptions(t *testing.T) {
	ctx := t.Context()
	unit := uow.NewUnitOfWork(
		mysql.NewConnectionPool(testEnv.connector.TransactionalClient()),
		subscriptiondb.NewRepositoryProvider,
	)
	svc := app.NewSubscriptionService(app.NewService(unit, nil), nil, time.Minute, time.Hour)
	owner := uuid.New()
	pending := domain.Key{
		UserID: owner,
		ID:     uuid.New(),
	}
	active := domain.Key{
		UserID: owner,
		ID:     uuid.New(),
	}
	expired := domain.Key{
		UserID: owner,
		ID:     uuid.New(),
	}
	other := domain.Key{
		UserID: uuid.New(),
		ID:     uuid.New(),
	}
	for _, item := range []struct {
		key    domain.Key
		status domain.Status
	}{
		{
			pending,
			domain.PendingPayment,
		},
		{
			active,
			domain.Active,
		},
		{
			expired,
			domain.Expired,
		},
		{
			other,
			domain.PendingPayment,
		},
	} {
		record, err := domain.NewSubscription(item.key, "run", domain.PlanModules())
		require.NoError(t, err)
		require.NoError(t, unit.ExecuteWithRepositoryProvider(ctx, func(p *subscriptiondb.RepositoryProvider) error {
			repo := p.Subscription(ctx)
			if _, err := repo.Create(record); err != nil {
				return err
			}
			record.Status = item.status
			return repo.Update(record)
		}))
	}
	current, err := svc.ListCurrent(ctx, owner, 100, 0)
	require.NoError(t, err)
	keys := make([]domain.Key, 0, len(current.Subscriptions))
	for _, record := range current.Subscriptions {
		keys = append(keys, record.Key)
	}
	require.ElementsMatch(t, []domain.Key{pending, active}, keys)
	requests, err := svc.ListPending(ctx, 100, 0)
	require.NoError(t, err)
	keys = keys[:0]
	for _, record := range requests {
		require.Equal(t, domain.PendingPayment, record.Status)
		keys = append(keys, record.Key)
	}
	require.Contains(t, keys, pending)
	require.Contains(t, keys, other)
	require.NotContains(t, keys, active)
	require.NotContains(t, keys, expired)
}
