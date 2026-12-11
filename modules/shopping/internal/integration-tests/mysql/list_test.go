package mysql_tests

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"testing"
	"uuid"

	auditevents "audit/api/events"
	shoppingapi "shopping/api/server/internalapi"
	"shopping/internal/shopping/app"
	"shopping/internal/shopping/domain"
	handler "shopping/internal/shopping/infra/handlers/internalapi"
	shoppingdb "shopping/internal/shopping/infra/mysql"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestShoppingListOwnershipRenameAndOutbox(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	client, service := f.client, f.service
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
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		envelope, err := event.Unmarshal(raw)
		require.NoError(t, err)
		var record auditevents.AuditRecordRequested
		require.Equal(t, "AuditRecordRequested", envelope.Type())
		require.NoError(t, envelope.UnmarshalPayload(&record))
		require.Equal(t, owner.String(), record.ActorId)
		actions = append(actions, record.Action)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Equal(t, []string{"access.owner_registered", "shopping_list.created", "shopping_list.renamed"}, actions)
}

func TestShoppingListCreationRollbackIncludesOutbox(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	client, unit, service := f.client, f.unit, f.service
	owner := uuid.New()
	f.createList(t, owner)
	var before int
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", "SELECT COUNT(*) FROM event_outbox").Scan(&before),
	)
	failure := errors.New("rollback")
	operationCtx, done := context.WithCancel(ctx)
	defer done()
	var rollbackID uuid.UUID
	err := unit.ExecuteWithRepositoryProvider(operationCtx, func(_ *shoppingdb.RepositoryProvider) error {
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
	require.Equal(t, before, count)
}

func TestShoppingListViewerCannotModify(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, stranger := uuid.New(), uuid.New()
	list, err := f.service.CreateList(ctx, owner, "Shared list")
	require.NoError(t, err)
	_, err = f.service.CreateManualDemand(ctx, owner, list.ID(), uuid.New(), 5)
	require.NoError(t, err)

	sharedService := f.service
	app.NewUserCheckingService(sharedService, existingUser{})
	require.NoError(t, sharedService.Grant(ctx, owner, list.ID(), stranger, domain.Viewer))
	shared, err := sharedService.GetList(ctx, stranger, list.ID())
	require.NoError(t, err)
	require.Equal(t, list.ID(), shared.ID())
	demands, err := sharedService.ListDemands(ctx, stranger, list.ID())
	require.NoError(t, err)
	require.NotEmpty(t, demands)
	require.ErrorIs(t, sharedService.RenameList(ctx, stranger, list.ID(), "Forbidden"), domain.ErrListNotFound)
}

type existingProduct struct{}

func (existingProduct) ProductExists(context.Context, uuid.UUID) (bool, error) {
	return true, nil
}

type allowedInventory struct{}

func (allowedInventory) CanEditInventory(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}

func TestManualDemandAndPurchase(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	client, service := f.client, f.service
	owner := uuid.New()
	listID := f.createList(t, owner)
	product, inventory, operation := uuid.New(), uuid.New(), uuid.New()
	demand, err := service.CreateManualDemand(ctx, owner, listID, product, 5)
	require.NoError(t, err)
	require.EqualValues(t, 5, demand.Remaining())
	demands, err := service.ListDemands(ctx, owner, listID)
	require.NoError(t, err)
	require.Len(t, demands, 1)
	require.NoError(t, service.ConfirmPurchase(ctx, owner, listID, operation, demand.Data().ID, inventory, 3))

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

func TestShoppingListAccessGRPC(t *testing.T) {
	f := newFixture(t)
	service := f.service
	owner, stranger := uuid.New(), uuid.New()
	list := f.createList(t, owner)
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
	request := &shoppingapi.CheckShoppingListAccessRequest{
		UserId:       owner.String(),
		ListId:       list.String(),
		RequiredRole: "owner",
	}
	result, err := client.CheckShoppingListAccess(t.Context(), request)
	require.NoError(t, err)
	require.True(t, result.GetAllowed())
	request.UserId = stranger.String()
	result, err = client.CheckShoppingListAccess(t.Context(), request)
	require.NoError(t, err)
	require.False(t, result.GetAllowed())
	request.UserId = "invalid"
	_, err = client.CheckShoppingListAccess(t.Context(), request)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}

type existingUser struct{}

func (existingUser) UserExists(context.Context, uuid.UUID) (bool, error) { return true, nil }

func TestShoppingListCompletionFollowsDemandAndReplenishment(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner := uuid.New()
	listID := f.createList(t, owner)
	product, inventory, operation := uuid.New(), uuid.New(), uuid.New()
	check := func(completed bool) {
		lists, err := f.service.ListLists(ctx, owner)
		require.NoError(t, err)
		require.Len(t, lists, 1)
		require.Equal(t, completed, lists[0].Completed())
	}
	check(false)
	demand, err := f.service.CreateManualDemand(ctx, owner, listID, product, 5)
	require.NoError(t, err)
	check(false)
	require.NoError(t, f.service.ConfirmPurchase(ctx, owner, listID, operation, demand.Data().ID, inventory, 5))
	check(false)
	require.NoError(t, f.service.ConfirmReplenishment(ctx, domain.Replenishment{
		OperationID: operation,
		InventoryID: inventory,
		ProductID:   product,
		Quantity:    5,
	}))
	check(true)
	next, err := f.service.CreateManualDemand(ctx, owner, listID, uuid.New(), 2)
	require.NoError(t, err)
	check(false)
	require.NoError(t, f.service.DeleteManualDemand(ctx, owner, listID, next.Data().ID))
	check(true)
}
