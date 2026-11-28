package persistence_tests

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
	"uuid"

	accessevents "access/api/events"
	"access/internal/access/app"
	"access/internal/access/domain"
	eventfactory "access/internal/access/infra/event"
	handler "access/internal/access/infra/handlers/events"
	accessdb "access/internal/access/infra/mysql"
	"access/internal/access/infra/mysql/migrations"
	notificationsevents "notifications/api/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/go-sdk/pkg/event/inbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/event/outbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/migrator"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"
)

type userDirectory map[uuid.UUID]bool

func (d userDirectory) UserExists(_ context.Context, userID uuid.UUID) (bool, error) {
	return d[userID], nil
}

func TestAccessRegistrationAndSharing(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	container, err := tcmysql.Run(ctx, "mysql:8.4",
		tcmysql.WithDatabase("access_test"),
		tcmysql.WithUsername("access"),
		tcmysql.WithPassword("access-test"),
	)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })
	dsn, err := container.ConnectionString(ctx, "parseTime=true")
	require.NoError(t, err)
	connector := mysql.NewConnector()
	require.NoError(t, connector.Open(dsn, mysql.Config{MaxConnections: 10}))
	t.Cleanup(func() { require.NoError(t, connector.Close()) })
	client := connector.TransactionalClient()
	runner, err := migrator.New(client, slog.Default())
	require.NoError(t, err)
	all := migrations.Database(client)
	require.NoError(t, runner.Migrate(ctx, "access", all[:len(all)-1]...))
	// A historical creator has already had their access revoked. Migration
	// must not infer creation provenance from the current owner.
	creator, papich, silver, viewer := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	legacy, err := domain.NewResource(domain.InventoryResource, uuid.New())
	require.NoError(t, err)
	legacyGrant, err := domain.NewGrant(legacy, papich, domain.Owner, creator, time.Now())
	require.NoError(t, err)
	require.NoError(t, accessdb.NewRepositoryProvider(client).Grant(ctx).Create(legacyGrant))
	require.NoError(t, runner.Migrate(ctx, "access", all...))
	require.NoError(t, runner.Migrate(ctx, "event-outbox", outbox.Migrations(client)...))
	require.NoError(t, runner.Migrate(ctx, "event-inbox", inbox.Migrations(client)...))

	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(client), accessdb.NewRepositoryProvider)
	dispatcher, _, err := outbox.Decorate(
		event.DispatcherFunc(func(context.Context, event.Envelope) error { return nil }),
		uow.NewLockableUnitOfWork(unit),
		outbox.Config{Transport: "test"},
	)
	require.NoError(t, err)
	service := app.NewUserCheckingService(
		app.NewService(unit, eventfactory.NewDispatcherFactory("access", dispatcher)),
		userDirectory{papich: true, silver: true, viewer: true},
	)

	t.Run("legacy permissions are preserved", func(t *testing.T) {
		require.NoError(t, service.RegisterOwner(ctx, legacy, creator))
		allowed, err := service.Check(ctx, creator, legacy, domain.Viewer)
		require.NoError(t, err)
		require.False(t, allowed)
		allowed, err = service.Check(ctx, papich, legacy, domain.Owner)
		require.NoError(t, err)
		require.True(t, allowed)
		require.ErrorIs(t, service.RegisterOwner(ctx, legacy, silver), domain.ErrInvalidGrant)
	})
	t.Run("registration rollback, replay and shared access", func(t *testing.T) {
		testRegistrationLifecycle(ctx, t, client, unit, service, papich, silver, viewer)
	})
}

func testRegistrationLifecycle(
	ctx context.Context,
	t *testing.T,
	client mysql.TransactionalClient,
	unit uow.UnitOfWorkWithRepositoryProvider[*accessdb.RepositoryProvider],
	service *app.Service,
	owner, editor, viewer uuid.UUID,
) {
	t.Helper()
	resource, err := domain.NewResource(domain.InventoryResource, uuid.New())
	require.NoError(t, err)
	request := &accessevents.ResourceOwnerRegistrationRequested{
		ResourceType: string(resource.Type),
		ResourceId:   resource.ID.String(),
		OwnerId:      owner.String(),
	}
	envelope, err := event.New(ctx, "inventory", "ResourceOwnerRegistrationRequested", request)
	require.NoError(t, err)
	base := handler.NewHandler(slog.Default(), service)
	consumer := "access-registration"
	failure := errors.New("fail after registration")
	failing, err := handler.WithInbox(event.HandlerFunc(func(ctx context.Context, e event.Envelope) error {
		if err := base.Handle(ctx, e); err != nil {
			return err
		}
		return failure
	}), unit, consumer)
	require.NoError(t, err)

	require.ErrorIs(t, failing.Handle(ctx, envelope), failure)
	allowed, err := service.Check(ctx, owner, resource, domain.Owner)
	require.NoError(t, err)
	require.False(t, allowed)

	wrapped, err := handler.WithInbox(base, unit, consumer)
	require.NoError(t, err)
	require.NoError(t, wrapped.Handle(ctx, envelope))
	require.NoError(t, wrapped.Handle(ctx, envelope))
	allowed, err = service.Check(ctx, owner, resource, domain.Owner)
	require.NoError(t, err)
	require.True(t, allowed)

	grant := app.ResourceAccess{Resource: resource, UserID: editor, Role: domain.Editor}
	require.NoError(t, service.Grant(ctx, owner, grant))
	require.NoError(t, service.Grant(ctx, owner, grant))
	require.NoError(t, service.RegisterOwner(ctx, resource, owner))
	require.ErrorIs(t, service.RegisterOwner(ctx, resource, editor), domain.ErrInvalidGrant)
	require.ErrorIs(t, service.Grant(ctx, owner, app.ResourceAccess{
		Resource: resource, UserID: uuid.New(), Role: domain.Viewer,
	}), domain.ErrInvalidGrant)
	require.NoError(t, service.Grant(ctx, owner, app.ResourceAccess{
		Resource: resource, UserID: viewer, Role: domain.Viewer,
	}))
	allowed, err = service.Check(ctx, viewer, resource, domain.Editor)
	require.NoError(t, err)
	require.False(t, allowed)
	require.ErrorIs(t, service.Revoke(ctx, viewer, resource, editor), domain.ErrAccessDenied)
	require.NoError(t, service.Revoke(ctx, owner, resource, editor))
	require.NoError(t, service.Grant(ctx, owner, grant))

	grant.Role = domain.Owner
	require.NoError(t, service.Grant(ctx, owner, grant))
	require.NoError(t, service.Revoke(ctx, editor, resource, owner))
	require.NoError(t, service.RegisterOwner(ctx, resource, owner))
	allowed, err = service.Check(ctx, owner, resource, domain.Viewer)
	require.NoError(t, err)
	require.False(t, allowed)

	rows, err := client.QueryContext(ctx, "test.notifications", "SELECT payload FROM event_outbox ORDER BY id")
	require.NoError(t, err)
	defer rows.Close()
	keys := map[string]bool{}
	granted := 0
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		message, err := event.Unmarshal(raw)
		require.NoError(t, err)
		if message.Type() != "NotificationRequested" {
			continue
		}
		var notice notificationsevents.NotificationRequested
		require.NoError(t, message.UnmarshalPayload(&notice))
		require.NotEmpty(t, notice.GetIdempotencyKey())
		require.False(t, keys[notice.GetIdempotencyKey()])
		keys[notice.GetIdempotencyKey()] = true
		if notice.GetUserId() == editor.String() && notice.GetKind() == "access.granted" {
			granted++
		}
	}
	require.NoError(t, rows.Err())
	require.Equal(t, 2, granted)
}
