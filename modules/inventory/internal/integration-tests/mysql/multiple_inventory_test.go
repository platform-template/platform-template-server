package mysql_tests

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/go-sdk/pkg/event/outbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	domainevent "github.com/distributed-programming-2026/lib/event"

	inventoryevents "inventory/api/events"
	internalapi "inventory/api/server/internalapi"
	"inventory/internal/inventory/app"
	"inventory/internal/inventory/domain"
	eventfactory "inventory/internal/inventory/infra/event"
	internalhandler "inventory/internal/inventory/infra/handlers/internalapi"
	publichandler "inventory/internal/inventory/infra/handlers/public"
	inventorymysql "inventory/internal/inventory/infra/mysql"
	"inventory/internal/inventory/infra/mysql/repository"
)

func newOutboxService(
	t *testing.T,
) (*app.Service, uow.UnitOfWorkWithRepositoryProvider[*inventorymysql.RepositoryProvider]) {
	t.Helper()
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(client), inventorymysql.NewRepositoryProvider)
	transport := event.DispatcherFunc(func(context.Context, event.Envelope) error { return nil })
	dispatcher, _, err := outbox.Decorate(transport, uow.NewLockableUnitOfWork(unit), outbox.Config{Transport: "test"})
	require.NoError(t, err)
	return app.NewService(unit, eventfactory.NewDispatcherFactory("inventory", dispatcher)), unit
}

func createTestInventory(t *testing.T, service *app.Service, name string) uuid.UUID {
	t.Helper()
	inventory, err := service.CreateOwnedInventory(t.Context(), uuid.New(), name)
	require.NoError(t, err)
	return inventory.ID()
}

func createTestProduct(t *testing.T, service *app.Service) uuid.UUID {
	t.Helper()
	product, err := service.CreateProduct(t.Context(), "inventory fixture "+uuid.New().String(), domain.UnitGrams)
	require.NoError(t, err)
	return product.ID()
}

func executeTestTransaction(
	ctx context.Context,
	unit uow.UnitOfWorkWithRepositoryProvider[*inventorymysql.RepositoryProvider],
	fn func(*inventorymysql.RepositoryProvider, context.Context) error,
) error {
	opCtx, done := context.WithCancel(ctx)
	defer done()
	return unit.ExecuteWithRepositoryProvider(
		opCtx,
		func(p *inventorymysql.RepositoryProvider) error { return fn(p, opCtx) },
	)
}

func TestReservationCannotConsumeFromAnotherInventory(t *testing.T) {
	ctx := t.Context()
	service, unit := newOutboxService(t)
	execute := func(fn func(*inventorymysql.RepositoryProvider, context.Context) error) error {
		return executeTestTransaction(ctx, unit, fn)
	}
	otherID := createTestInventory(t, service, "Морозилка")
	productID := createTestProduct(t, service)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), otherID, productID, 20))
	legacyID, reservationID := testInventoryID, uuid.New()
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), legacyID, productID, 10))
	require.NoError(
		t,
		service.Reserve(ctx, legacyID, reservationID, []domain.ReservationItem{{ProductID: productID, Quantity: 4}}),
	)
	require.NoError(t, execute(func(p *inventorymysql.RepositoryProvider, c context.Context) error {
		legacy, err := p.Stock(c).GetByProductID(legacyID, productID)
		require.NoError(t, err)
		require.EqualValues(t, 10, legacy.Quantity)
		require.EqualValues(t, 4, legacy.ReservedQuantity)
		other, err := p.Stock(c).GetByProductID(otherID, productID)
		require.NoError(t, err)
		require.EqualValues(t, 20, other.Quantity)
		require.ErrorIs(
			t,
			ignoreTransition(p.Reservation(c).Consume(otherID, reservationID)),
			domain.ErrReservationConflict,
		)
		return ignoreTransition(p.Reservation(c).Consume(legacyID, reservationID))
	}))
	require.NoError(t, execute(func(p *inventorymysql.RepositoryProvider, c context.Context) error {
		legacy, err := p.Stock(c).GetByProductID(legacyID, productID)
		require.NoError(t, err)
		require.EqualValues(t, 6, legacy.Quantity)
		require.Zero(t, legacy.ReservedQuantity)
		other, err := p.Stock(c).GetByProductID(otherID, productID)
		require.NoError(t, err)
		require.EqualValues(t, 20, other.Quantity)
		return ignoreTransition(p.Reservation(c).Consume(legacyID, reservationID))
	}))
}

func TestReservationRepositoryRejectsConflictsAndLateDelivery(t *testing.T) {
	ctx := t.Context()
	service, unit := newOutboxService(t)
	execute := func(fn func(*inventorymysql.RepositoryProvider, context.Context) error) error {
		return executeTestTransaction(ctx, unit, fn)
	}
	otherID := createTestInventory(t, service, "Reservation lifecycle")
	require.NoError(t, execute(func(p *inventorymysql.RepositoryProvider, c context.Context) error {
		product, err := domain.NewProduct(uuid.New(), "молоко fixture "+uuid.New().String(), domain.UnitMillilitres)
		if err != nil {
			return err
		}
		if err := p.Product(c).Create(&product); err != nil {
			return err
		}
		stock, err := p.Stock(c).GetByProductID(otherID, product.ID())
		require.NoError(t, err)
		require.Nil(t, stock)
		if err := p.Stock(c).Add(otherID, product.ID(), 8); err != nil {
			return err
		}
		id := uuid.New()
		reservation, err := domain.NewReservation(
			id,
			otherID,
			[]domain.ReservationItem{{ProductID: product.ID(), Quantity: 6}},
		)
		if err != nil {
			return err
		}
		if err := ignoreTransition(p.Reservation(c).Reserve(reservation)); err != nil {
			return err
		}
		require.NoError(t, ignoreTransition(p.Reservation(c).Reserve(reservation)))
		require.ErrorIs(t, p.Stock(c).Remove(otherID, product.ID(), 3), domain.ErrInsufficientStock)
		conflict, err := domain.NewReservation(
			id,
			otherID,
			[]domain.ReservationItem{{ProductID: product.ID(), Quantity: 5}},
		)
		require.NoError(t, err)
		require.ErrorIs(t, ignoreTransition(p.Reservation(c).Reserve(conflict)), domain.ErrReservationConflict)
		if err := ignoreTransition(p.Reservation(c).Release(otherID, id)); err != nil {
			return err
		}
		require.ErrorIs(t, ignoreTransition(p.Reservation(c).Reserve(conflict)), domain.ErrReservationConflict)
		require.ErrorIs(t, ignoreTransition(p.Reservation(c).Reserve(reservation)), domain.ErrReservationCancelled)
		markerID := uuid.New()
		if err := ignoreTransition(p.Reservation(c).Release(otherID, markerID)); err != nil {
			return err
		}
		marker, err := domain.NewReservation(
			markerID,
			otherID,
			[]domain.ReservationItem{{ProductID: product.ID(), Quantity: 1}},
		)
		require.NoError(t, err)
		require.ErrorIs(t, ignoreTransition(p.Reservation(c).Reserve(marker)), domain.ErrReservationCancelled)
		return nil
	}))
}

func TestMissingStockRollsBackPartialReservation(t *testing.T) {
	ctx := t.Context()
	service, unit := newOutboxService(t)
	execute := func(fn func(*inventorymysql.RepositoryProvider, context.Context) error) error {
		return executeTestTransaction(ctx, unit, fn)
	}
	otherID := createTestInventory(t, service, "Морозилка")
	productID := createTestProduct(t, service)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), otherID, productID, 20))
	missingID, failedReservationID := productID, uuid.New()
	for i := len(missingID) - 1; i >= 0; i-- {
		missingID[i]++
		if missingID[i] != 0 {
			break
		}
	}
	require.NoError(t, execute(func(p *inventorymysql.RepositoryProvider, c context.Context) error {
		product, err := domain.NewProduct(missingID, "кефир fixture "+uuid.New().String(), domain.UnitMillilitres)
		if err != nil {
			return err
		}
		return p.Product(c).Create(&product)
	}))
	require.ErrorIs(t, execute(func(p *inventorymysql.RepositoryProvider, c context.Context) error {
		reservation, err := domain.NewReservation(failedReservationID, otherID, []domain.ReservationItem{
			{ProductID: productID, Quantity: 1},
			{ProductID: missingID, Quantity: 1},
		})
		if err != nil {
			return err
		}
		return ignoreTransition(p.Reservation(c).Reserve(reservation))
	}), domain.ErrInsufficientStock)
	require.NoError(t, execute(func(p *inventorymysql.RepositoryProvider, c context.Context) error {
		stock, err := p.Stock(c).GetByProductID(otherID, productID)
		require.NoError(t, err)
		require.Zero(t, stock.ReservedQuantity)
		reservation, err := p.Reservation(c).GetByID(otherID, failedReservationID)
		require.NoError(t, err)
		require.Nil(t, reservation)
		return nil
	}))
}

func TestNestedStockTransactionRollsBack(t *testing.T) {
	ctx := t.Context()
	service, unit := newOutboxService(t)
	execute := func(fn func(*inventorymysql.RepositoryProvider, context.Context) error) error {
		return executeTestTransaction(ctx, unit, fn)
	}
	otherID := createTestInventory(t, service, "Морозилка")
	productID := createTestProduct(t, service)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), otherID, productID, 20))
	rollback := errors.New("roll back outer transaction")
	opCtx, done := context.WithCancel(app.WithTrustedInternal(ctx))
	err := unit.ExecuteWithRepositoryProvider(opCtx, func(_ *inventorymysql.RepositoryProvider) error {
		if err := service.AddStock(opCtx, otherID, productID, 7); err != nil {
			return err
		}
		return rollback
	})
	done()
	require.ErrorIs(t, err, rollback)
	require.NoError(t, execute(func(p *inventorymysql.RepositoryProvider, c context.Context) error {
		stock, err := p.Stock(c).GetByProductID(otherID, productID)
		require.NoError(t, err)
		require.EqualValues(t, 20, stock.Quantity)
		return nil
	}))
}

func TestInventoryAndStockLifecycle(t *testing.T) {
	ctx := t.Context()
	service, _ := newOutboxService(t)
	productID := createTestProduct(t, service)
	newInventory, err := service.CreateOwnedInventory(ctx, uuid.New(), "Шкаф")
	require.NoError(t, err)
	require.NoError(t, service.RenameInventory(app.WithTrustedInternal(ctx), newInventory.ID(), "Буфет"))
	loaded, err := service.GetInventory(app.WithTrustedInternal(ctx), newInventory.ID())
	require.NoError(t, err)
	require.Equal(t, "Буфет", loaded.Name())
	stock, err := service.GetStock(app.WithTrustedInternal(ctx), newInventory.ID(), productID)
	require.NoError(t, err)
	require.Nil(t, stock)
	require.NoError(t, service.CreateStock(app.WithTrustedInternal(ctx), newInventory.ID(), productID))
	require.ErrorIs(
		t,
		service.CreateStock(app.WithTrustedInternal(ctx), newInventory.ID(), productID),
		domain.ErrStockExists,
	)
	stock, err = service.GetStock(app.WithTrustedInternal(ctx), newInventory.ID(), productID)
	require.NoError(t, err)
	require.NotNil(t, stock)
	require.Zero(t, stock.Quantity)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), newInventory.ID(), productID, 5))
	require.NoError(t, service.RemoveStock(app.WithTrustedInternal(ctx), newInventory.ID(), productID, 2))
	stock, err = service.GetStock(app.WithTrustedInternal(ctx), newInventory.ID(), productID)
	require.NoError(t, err)
	require.EqualValues(t, 3, stock.Quantity)
}

func TestInventoryGRPCReservationLifecycle(t *testing.T) {
	ctx := t.Context()
	service, _ := newOutboxService(t)
	productID := createTestProduct(t, service)
	newInventory, err := service.CreateOwnedInventory(ctx, uuid.New(), "GRPC inventory")
	require.NoError(t, err)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), newInventory.ID(), productID, 3))
	grpcHandler := internalhandler.NewHandler(service, slog.Default())
	response, err := grpcHandler.GetStock(ctx, &internalapi.GetStockRequest{
		InventoryId: newInventory.ID().String(), ProductId: productID.String(),
	})
	require.NoError(t, err)
	require.True(t, response.Exists)
	require.EqualValues(t, 3, response.Available)
	reservation := &internalapi.ReserveRequest{
		InventoryId: newInventory.ID().String(), ReservationId: uuid.New().String(),
		Items: []*internalapi.ReservationItem{{ProductId: productID.String(), Quantity: 2}},
	}
	_, err = grpcHandler.Reserve(ctx, reservation)
	require.NoError(t, err)
	_, err = grpcHandler.Reserve(ctx, reservation)
	require.NoError(t, err)
	_, err = grpcHandler.Consume(ctx, &internalapi.ReservationRequest{
		InventoryId: newInventory.ID().String(), ReservationId: reservation.ReservationId,
	})
	require.NoError(t, err)
	_, err = grpcHandler.Reserve(ctx, reservation)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	_, err = grpcHandler.GetStock(
		ctx,
		&internalapi.GetStockRequest{InventoryId: "invalid", ProductId: productID.String()},
	)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = grpcHandler.Release(ctx, &internalapi.ReservationRequest{
		InventoryId: uuid.New().String(), ReservationId: uuid.New().String(),
	})
	require.Equal(t, codes.NotFound, status.Code(err))
}

func TestOwnedInventoryRegistrationAndGRPC(t *testing.T) {
	ctx := t.Context()
	service, _ := newOutboxService(t)
	legacyID := testInventoryID
	grpcHandler := internalhandler.NewHandler(service, slog.Default())
	ownerID, strangerID := uuid.New(), uuid.New()
	owned, err := service.CreateOwnedInventory(ctx, ownerID, "Холодильник")
	require.NoError(t, err)
	var payload []byte
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.last_event", `SELECT payload FROM event_outbox ORDER BY id DESC LIMIT 1 OFFSET 1`).
			Scan(&payload),
	)
	envelope, err := event.Unmarshal(payload)
	require.NoError(t, err)
	require.Equal(t, "InventoryCreated", envelope.Type())
	var created inventoryevents.InventoryCreated
	require.NoError(t, envelope.UnmarshalPayload(&created))
	require.Equal(t, owned.ID().String(), created.InventoryId)
	require.Equal(t, ownerID.String(), created.ActorId)
	isOwner, err := service.Check(ctx, ownerID, owned.ID(), domain.Owner)
	require.NoError(t, err)
	require.True(t, isOwner)
	isOwner, err = service.Check(ctx, strangerID, owned.ID(), domain.Owner)
	require.NoError(t, err)
	require.False(t, isOwner)
	ownership, err := grpcHandler.CheckInventoryAccess(
		ctx,
		&internalapi.CheckInventoryAccessRequest{
			RequiredRole: string(domain.Owner),
			UserId:       ownerID.String(),
			InventoryId:  owned.ID().String(),
		},
	)
	require.NoError(t, err)
	require.True(t, ownership.GetAllowed())
	ownership, err = grpcHandler.CheckInventoryAccess(
		ctx,
		&internalapi.CheckInventoryAccessRequest{
			RequiredRole: string(domain.Owner),
			UserId:       strangerID.String(),
			InventoryId:  owned.ID().String(),
		},
	)
	require.NoError(t, err)
	require.False(t, ownership.GetAllowed())
	ownership, err = grpcHandler.CheckInventoryAccess(
		ctx,
		&internalapi.CheckInventoryAccessRequest{
			RequiredRole: string(domain.Owner),
			UserId:       ownerID.String(),
			InventoryId:  uuid.New().String(),
		},
	)
	require.NoError(t, err)
	require.False(t, ownership.GetAllowed())
	_, err = grpcHandler.CheckInventoryAccess(
		ctx,
		&internalapi.CheckInventoryAccessRequest{
			RequiredRole: string(domain.Owner),
			UserId:       "invalid",
			InventoryId:  owned.ID().String(),
		},
	)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	isOwner, err = service.Check(ctx, ownerID, legacyID, domain.Owner)
	require.NoError(t, err)
	require.False(t, isOwner)
	inventories, _, err := service.ListAccessibleInventoriesWithRoles(ctx, ownerID)
	require.NoError(t, err)
	require.Len(t, inventories, 1)
	require.Equal(t, owned.ID(), inventories[0].ID())
	inventories, _, err = service.ListAccessibleInventoriesWithRoles(ctx, strangerID)
	require.NoError(t, err)
	require.Empty(t, inventories)
}

func TestOwnedInventoryAndOutboxRollback(t *testing.T) {
	ctx := t.Context()
	service, unit := newOutboxService(t)
	ownerID := uuid.New()
	rollback := errors.New("roll back outer transaction")
	var inventoryCountBefore, inventoryCountAfter int
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.inventory.count", `SELECT COUNT(*) FROM inventories`).
			Scan(&inventoryCountBefore),
	)
	dispatchFailure := errors.New("outbox failure")
	failingService := app.NewService(unit, failingDispatcherFactory{err: dispatchFailure})
	_, err := failingService.CreateOwnedInventory(ctx, ownerID, "Без события")
	require.ErrorIs(t, err, dispatchFailure)
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.inventory.count", `SELECT COUNT(*) FROM inventories`).
			Scan(&inventoryCountAfter),
	)
	require.Equal(t, inventoryCountBefore, inventoryCountAfter)
	var rolledBackID uuid.UUID
	var eventsBefore, eventsAfter int
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.count_outbox", `SELECT COUNT(*) FROM event_outbox`).Scan(&eventsBefore),
	)
	opCtx, done := context.WithCancel(ctx)
	err = unit.ExecuteWithRepositoryProvider(opCtx, func(_ *inventorymysql.RepositoryProvider) error {
		inventory, err := service.CreateOwnedInventory(opCtx, ownerID, "Не создан")
		if err != nil {
			return err
		}
		rolledBackID = inventory.ID()
		return rollback
	})
	done()
	require.ErrorIs(t, err, rollback)
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.count_outbox", `SELECT COUNT(*) FROM event_outbox`).Scan(&eventsAfter),
	)
	require.Equal(t, eventsBefore, eventsAfter)
	_, err = service.GetInventory(app.WithTrustedInternal(ctx), rolledBackID)
	require.ErrorIs(t, err, domain.ErrInventoryNotFound)
	isOwner, err := service.Check(ctx, ownerID, rolledBackID, domain.Owner)
	require.NoError(t, err)
	require.False(t, isOwner)
}

func TestOwnedInventoryHTTP(t *testing.T) {
	ctx := t.Context()
	service, _ := newOutboxService(t)
	ownerID, strangerID := uuid.New(), uuid.New()
	productID := createTestProduct(t, service)
	owned, err := service.CreateOwnedInventory(ctx, ownerID, "HTTP inventory")
	require.NoError(t, err)
	testPublicHTTP(t, service, client, ownerID, strangerID, testInventoryID, owned.ID(), productID)
}

func TestReservationOutboxIdempotencyAndRollback(t *testing.T) {
	ctx := t.Context()
	service, _ := newOutboxService(t)
	inventoryID := createTestInventory(t, service, "Outbox inventory")
	productID := createTestProduct(t, service)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), inventoryID, productID, 20))
	testReservationEvents(t, service, client, inventoryID, productID)
}

func testReservationEvents(
	t *testing.T,
	service *app.Service,
	client mysql.TransactionalClient,
	inventoryID, productID uuid.UUID,
) {
	t.Helper()
	id, markerID := uuid.New(), uuid.New()
	items := []domain.ReservationItem{{ProductID: productID, Quantity: 1}}
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(client), inventorymysql.NewRepositoryProvider)
	failure := errors.New("outbox unavailable")
	failingService := app.NewService(unit, failingDispatcherFactory{err: failure})
	failedID := uuid.New()
	before, err := service.GetStock(app.WithTrustedInternal(t.Context()), inventoryID, productID)
	require.NoError(t, err)
	require.ErrorIs(t, failingService.Reserve(t.Context(), inventoryID, failedID, items), failure)
	reservation, err := repository.NewReservationRepository(t.Context(), client).GetByID(inventoryID, failedID)
	require.NoError(t, err)
	require.Nil(t, reservation)
	after, err := service.GetStock(app.WithTrustedInternal(t.Context()), inventoryID, productID)
	require.NoError(t, err)
	require.Equal(t, before.ReservedQuantity, after.ReservedQuantity)
	results := make(chan error, 2)
	var group sync.WaitGroup
	for range 2 {
		group.Add(1)
		go func() {
			defer group.Done()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			results <- service.Reserve(ctx, inventoryID, id, items)
		}()
	}
	group.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	require.NoError(t, service.Consume(t.Context(), inventoryID, id))
	require.NoError(t, service.Consume(t.Context(), inventoryID, id))
	require.NoError(t, service.Release(t.Context(), inventoryID, markerID))
	require.NoError(t, service.Release(t.Context(), inventoryID, markerID))
	rows, err := client.QueryContext(t.Context(), "test.outbox.events", `SELECT payload FROM event_outbox`)
	require.NoError(t, err)
	defer rows.Close()
	counts := make(map[string]int)
	for rows.Next() {
		var payload []byte
		require.NoError(t, rows.Scan(&payload))
		envelope, err := event.Unmarshal(payload)
		require.NoError(t, err)
		switch envelope.Type() {
		case "ReservationCreated":
			var item inventoryevents.ReservationCreated
			require.NoError(t, envelope.UnmarshalPayload(&item))
			if item.ReservationId == id.String() {
				counts[envelope.Type()]++
				require.Len(t, item.Items, 1)
				require.Equal(t, productID.String(), item.Items[0].ProductId)
			}
		case "ReservationConsumed":
			var item inventoryevents.ReservationConsumed
			require.NoError(t, envelope.UnmarshalPayload(&item))
			if item.ReservationId == id.String() {
				counts[envelope.Type()]++
			}
		case "ReservationCancelled":
			var item inventoryevents.ReservationCancelled
			require.NoError(t, envelope.UnmarshalPayload(&item))
			if item.ReservationId == markerID.String() {
				counts[envelope.Type()]++
			}
		}
	}
	require.NoError(t, rows.Err())
	require.Equal(
		t,
		map[string]int{"ReservationCreated": 1, "ReservationConsumed": 1, "ReservationCancelled": 1},
		counts,
	)
}

type failingDispatcherFactory struct{ err error }

func (f failingDispatcherFactory) NewDispatcher(context.Context) domainevent.Dispatcher {
	return failingDispatcher(f)
}

type failingDispatcher struct{ err error }

func (d failingDispatcher) Dispatch(proto.Message) error { return d.err }

func testPublicHTTP(
	t *testing.T,
	service *app.Service,
	client mysql.TransactionalClient,
	ownerID, strangerID, legacyID, ownedID, productID uuid.UUID,
) {
	t.Helper()
	router := chi.NewRouter()
	users := map[string]uuid.UUID{"owner": ownerID, "stranger": strangerID}
	register, err := publichandler.Register(service, slog.Default())
	require.NoError(t, err)
	require.NoError(t, register(router))
	request := func(method, path, token, body, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if user, ok := users[token]; ok {
			req.Header.Set("X-Auth-User", user.String())
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.Header.Set("X-User-ID", ownerID.String())
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	base := "/api/public/v1/inventories/" + ownedID.String()
	created := request("POST", "/api/public/v1/inventories", "owner", `{"name":"Морозилка"}`, "")
	require.Equal(t, http.StatusCreated, created.Code)
	var createdInventory struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &createdInventory))
	require.NotEmpty(t, createdInventory.ID)
	require.Equal(
		t,
		http.StatusNotFound,
		request("GET", "/api/public/v1/inventories/"+createdInventory.ID, "stranger", "", "").Code,
	)
	list := request("GET", "/api/public/v1/inventories", "stranger", "", "")
	require.Equal(t, http.StatusOK, list.Code)
	require.NotContains(t, list.Body.String(), createdInventory.ID)
	require.Equal(t, http.StatusUnauthorized, request("GET", base, "", "", "").Code)
	require.Equal(t, http.StatusNotFound, request("GET", base, "stranger", "", "").Code)
	require.Equal(
		t,
		http.StatusNotFound,
		request("GET", "/api/public/v1/inventories/"+legacyID.String(), "owner", "", "").Code,
	)
	require.Equal(t, http.StatusOK, request("GET", base, "owner", "", "").Code)
	stockPath := base + "/stocks/" + productID.String()
	httpResponse := request("GET", stockPath, "owner", "", "")
	require.Equal(t, http.StatusOK, httpResponse.Code)
	require.Contains(t, httpResponse.Body.String(), `"exists":false`)
	require.Equal(
		t,
		http.StatusForbidden,
		request("POST", stockPath+"/add", "owner", `{"quantity":5}`, "https://example.org").Code,
	)
	require.Equal(t, http.StatusNotFound, request("POST", stockPath+"/add", "stranger", `{"quantity":5}`, "").Code)
	require.Equal(t, http.StatusNoContent, request("POST", stockPath+"/add", "owner", `{"quantity":5}`, "").Code)
	var payload []byte
	require.NoError(
		t,
		client.QueryRowContext(t.Context(), "test.last_event", `SELECT payload FROM event_outbox ORDER BY id DESC LIMIT 1 OFFSET 1`).
			Scan(&payload),
	)
	envelope, err := event.Unmarshal(payload)
	require.NoError(t, err)
	var adjusted inventoryevents.StockAdjusted
	require.NoError(t, envelope.UnmarshalPayload(&adjusted))
	require.Equal(t, ownerID.String(), adjusted.ActorId)
	require.EqualValues(t, 5, adjusted.QuantityDelta)
	httpResponse = request("GET", stockPath, "owner", "", "")
	require.Equal(t, http.StatusOK, httpResponse.Code)
	require.Contains(t, httpResponse.Body.String(), `"quantity":5`)
}

func ignoreTransition(_ bool, err error) error { return err }
