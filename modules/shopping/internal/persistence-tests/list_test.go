package persistence_tests

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"testing"
	"time"
	"uuid"

	sharedaccess "github.com/distributed-programming-2026/lib/access"
	"github.com/distributed-programming-2026/lib/nutrition"

	accessevents "access/api/events"
	auditevents "audit/api/events"
	shoppingapi "shopping/api/server/internalapi"
	"shopping/internal/shopping/app"
	"shopping/internal/shopping/domain"
	eventfactory "shopping/internal/shopping/infra/event"
	handler "shopping/internal/shopping/infra/handlers/internalapi"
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
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestShoppingLists(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	container, err := tcmysql.Run(
		ctx,
		"mysql:8.4",
		tcmysql.WithDatabase("shopping_test"),
		tcmysql.WithUsername("shopping"),
		tcmysql.WithPassword("test-password"),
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
	require.NoError(t, runner.Migrate(ctx, "shopping", migrations.Database(client)...))
	require.NoError(t, runner.Migrate(ctx, "event-outbox", outbox.Migrations(client)...))
	require.NoError(t, runner.Migrate(ctx, "event-inbox", inbox.Migrations(client)...))
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(client), shoppingdb.NewRepositoryProvider)
	dispatcher, _, err := outbox.Decorate(
		event.DispatcherFunc(func(context.Context, event.Envelope) error { return nil }),
		uow.NewLockableUnitOfWork(unit),
		outbox.Config{Transport: "test"},
	)
	require.NoError(t, err)
	service := app.NewService(unit, eventfactory.NewDispatcherFactory("shopping", dispatcher))
	app.NewProductCheckingService(service, existingProduct{})
	app.NewInventoryAccessCheckingService(service, allowedInventory{})
	owner, stranger := uuid.New(), uuid.New()
	list, err := service.CreateList(ctx, owner, "Week")
	require.NoError(t, err)
	require.NoError(t, service.RenameList(ctx, owner, list.ID(), "New"))
	require.NoError(t, service.RenameList(ctx, owner, list.ID(), "New"))
	_, err = service.GetList(ctx, stranger, list.ID())
	require.ErrorIs(t, err, domain.ErrListNotFound)
	require.ErrorIs(t, service.RenameList(ctx, stranger, list.ID(), "No"), domain.ErrListNotFound)
	lists, err := service.ListLists(ctx, owner)
	require.NoError(t, err)
	require.Len(t, lists, 1)
	require.Equal(t, "New", lists[0].Name())
	rows, err := client.QueryContext(ctx, "test.audit", `SELECT payload FROM event_outbox ORDER BY id`)
	require.NoError(t, err)
	var actions []string
	registrations := 0
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		envelope, err := event.Unmarshal(raw)
		require.NoError(t, err)
		if envelope.Type() == "ResourceOwnerRegistrationRequested" {
			var request accessevents.ResourceOwnerRegistrationRequested
			require.NoError(t, envelope.UnmarshalPayload(&request))
			require.Equal(t, "shopping_list", request.ResourceType)
			require.Equal(t, owner.String(), request.OwnerId)
			require.Equal(t, list.ID().String(), request.ResourceId)
			registrations++
			continue
		}
		var record auditevents.AuditRecordRequested
		require.Equal(t, "AuditRecordRequested", envelope.Type())
		require.NoError(t, envelope.UnmarshalPayload(&record))
		require.Equal(t, owner.String(), record.ActorId)
		actions = append(actions, record.Action)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Equal(t, 1, registrations)
	require.Equal(t, []string{"shopping_list.created", "shopping_list.renamed"}, actions)
	failure := errors.New("rollback")
	operationCtx, done := context.WithCancel(ctx)
	defer done()
	var rollbackID uuid.UUID
	err = unit.ExecuteWithRepositoryProvider(operationCtx, func(_ *shoppingdb.RepositoryProvider) error {
		created, err := service.CreateList(operationCtx, owner, "Rollback")
		if err != nil {
			return err
		}
		rollbackID = created.ID()
		return failure
	})
	require.ErrorIs(t, err, failure)
	_, err = service.GetList(ctx, owner, rollbackID)
	require.ErrorIs(t, err, domain.ErrListNotFound)
	var count int
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", `SELECT COUNT(*) FROM event_outbox`).Scan(&count),
	)
	require.Equal(t, 3, count)
	testListOwnerGRPC(t, service, owner, stranger, list.ID())
	testManualDemandAndPurchase(ctx, t, client, service, owner, list.ID())
	t.Run("viewer reads but cannot modify shared list", func(t *testing.T) {
		sharedService := app.NewService(unit, eventfactory.NewDispatcherFactory("shopping", dispatcher))
		app.NewAccessCheckingService(sharedService, viewerAccess{userID: stranger, listID: list.ID()})
		shared, err := sharedService.GetList(ctx, stranger, list.ID())
		require.NoError(t, err)
		require.Equal(t, list.ID(), shared.ID())
		demands, err := sharedService.ListDemands(ctx, stranger, list.ID())
		require.NoError(t, err)
		require.NotEmpty(t, demands)
		require.ErrorIs(t, sharedService.RenameList(ctx, stranger, list.ID(), "Forbidden"), domain.ErrListNotFound)
	})
	t.Run("shortage inbox", func(t *testing.T) {
		testShortageInbox(ctx, t, client, unit, service, owner, list.ID())
	})
	t.Run("purchase projection ordering", func(t *testing.T) {
		testPurchaseProjectionOrdering(ctx, t, service, owner)
	})
	t.Run("oversized new purchase rolls back and legacy replay stays idempotent", func(t *testing.T) {
		list, err := service.CreateList(ctx, owner, "Numeric boundaries")
		require.NoError(t, err)
		product, inventory, operation := uuid.New(), uuid.New(), uuid.New()
		demand, err := service.CreateManualDemand(ctx, owner, list.ID(), product, 5)
		require.NoError(t, err)
		demandID := demand.Data().ID
		quantity := nutrition.MaxQuantity + 1
		require.ErrorIs(
			t,
			service.ConfirmPurchase(ctx, owner, list.ID(), operation, demandID, inventory, quantity),
			domain.ErrInvalidPurchase,
		)
		history, err := service.ListPurchases(ctx, owner, list.ID(), demandID)
		require.NoError(t, err)
		require.Empty(t, history)
		// Seed an operation accepted before the new command limit.
		require.NoError(t, unit.ExecuteWithRepositoryProvider(ctx, func(p *shoppingdb.RepositoryProvider) error {
			purchase, err := domain.NewPurchase(
				domain.PurchaseData{
					ID:          operation,
					DemandID:    demandID,
					ProductID:   product,
					InventoryID: inventory,
					Quantity:    quantity,
				},
			)
			if err != nil {
				return err
			}
			_, err = p.Purchase(ctx).Create(list.ID(), purchase)
			if err != nil {
				return err
			}
			locked, err := p.Demand(ctx).Lock(list.ID(), demandID)
			if err != nil {
				return err
			}
			_, err = locked.ApplyPurchase(purchase)
			if err != nil {
				return err
			}
			return p.Demand(ctx).Update(locked)
		}))
		require.NoError(t, service.ConfirmPurchase(ctx, owner, list.ID(), operation, demandID, inventory, quantity))
		history, err = service.ListPurchases(ctx, owner, list.ID(), demandID)
		require.NoError(t, err)
		require.Len(t, history, 1)
		demands, err := service.ListDemands(ctx, owner, list.ID())
		require.NoError(t, err)
		require.Len(t, demands, 1)
		require.Equal(t, quantity, demands[0].Data().Purchased)
	})
	testHistoricalOwnerBackfill(ctx, t, client, unit)
}

type existingProduct struct{}

func (existingProduct) ProductExists(context.Context, uuid.UUID) (bool, error) {
	return true, nil
}

type allowedInventory struct{}

func (allowedInventory) CanEditInventory(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}

type viewerAccess struct {
	userID uuid.UUID
	listID uuid.UUID
}

func (v viewerAccess) CanViewShoppingList(_ context.Context, userID, listID uuid.UUID) (bool, error) {
	return userID == v.userID && listID == v.listID, nil
}

func (viewerAccess) CanEditShoppingList(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}

func (v viewerAccess) ListShoppingLists(_ context.Context, userID uuid.UUID) (sharedaccess.ResourceRoles, error) {
	if userID == v.userID {
		return sharedaccess.ResourceRoles{v.listID: "viewer"}, nil
	}
	return nil, nil
}

func testManualDemandAndPurchase(
	ctx context.Context,
	t *testing.T,
	client mysql.TransactionalClient,
	service *app.Service,
	owner, listID uuid.UUID,
) {
	t.Helper()
	product, inventory, operation := uuid.New(), uuid.New(), uuid.New()
	demand, err := service.CreateManualDemand(ctx, owner, listID, product, 5)
	require.NoError(t, err)
	require.EqualValues(t, 5, demand.Remaining())
	demands, err := service.ListDemands(ctx, owner, listID)
	require.NoError(t, err)
	require.Len(t, demands, 1)
	require.NoError(t, service.ConfirmPurchase(ctx, owner, listID, operation, demand.Data().ID, inventory, 3))
	// Retrying the same client operation must not duplicate the purchase or demand total.
	require.NoError(t, service.ConfirmPurchase(ctx, owner, listID, operation, demand.Data().ID, inventory, 3))
	demands, err = service.ListDemands(ctx, owner, listID)
	require.NoError(t, err)
	require.EqualValues(t, 3, demands[0].Data().Purchased)
	var purchases int
	require.NoError(
		t,
		client.QueryRowContext(
			ctx,
			"test.purchase.count",
			`SELECT COUNT(*) FROM shopping_purchases WHERE id = ?`,
			operation[:],
		).Scan(&purchases),
	)
	require.Equal(t, 1, purchases)
	history, err := service.ListPurchases(ctx, owner, listID, demand.Data().ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, operation, history[0].ID)
	require.False(t, history[0].Replenished)
	_, err = service.ListPurchases(ctx, uuid.New(), listID, demand.Data().ID)
	require.ErrorIs(t, err, domain.ErrListNotFound)

	confirmation := domain.Replenishment{
		OperationID: operation,
		InventoryID: inventory,
		ProductID:   product,
		Quantity:    4,
	}
	require.ErrorIs(t, service.ConfirmReplenishment(ctx, confirmation), domain.ErrDemandConflict)
	history, err = service.ListPurchases(ctx, owner, listID, demand.Data().ID)
	require.NoError(t, err)
	require.False(t, history[0].Replenished)
	confirmation.Quantity = 3
	require.NoError(t, service.ConfirmReplenishment(ctx, confirmation))
	require.NoError(t, service.ConfirmReplenishment(ctx, confirmation))
	history, err = service.ListPurchases(ctx, owner, listID, demand.Data().ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.True(t, history[0].Replenished)
	require.NoError(t, service.UpdateManualDemand(ctx, owner, listID, demand.Data().ID, 5))
	require.ErrorIs(t, service.UpdateManualDemand(ctx, owner, listID, demand.Data().ID, 2), domain.ErrInvalidDemand)
	require.NoError(t, service.UpdateManualDemand(ctx, owner, listID, demand.Data().ID, 4))
	require.NoError(t, service.DeleteManualDemand(ctx, owner, listID, demand.Data().ID))
	require.ErrorIs(t, service.UpdateManualDemand(ctx, owner, listID, demand.Data().ID, 4), domain.ErrInvalidDemand)
	history, err = service.ListPurchases(ctx, owner, listID, demand.Data().ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, operation, history[0].ID)
	require.True(t, history[0].Replenished)
}

func testListOwnerGRPC(t *testing.T, service *app.Service, owner, stranger, list uuid.UUID) {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	shoppingapi.RegisterShoppingServiceServer(server, handler.NewHandler(service, slog.Default()))
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient(
		"passthrough:///shopping",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	client := shoppingapi.NewShoppingServiceClient(conn)
	request := &shoppingapi.IsListOwnerRequest{UserId: owner.String(), ListId: list.String()}
	result, err := client.IsListOwner(t.Context(), request)
	require.NoError(t, err)
	require.True(t, result.GetIsOwner())
	request.UserId = stranger.String()
	result, err = client.IsListOwner(t.Context(), request)
	require.NoError(t, err)
	require.False(t, result.GetIsOwner())
	request.UserId = "invalid"
	_, err = client.IsListOwner(t.Context(), request)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
