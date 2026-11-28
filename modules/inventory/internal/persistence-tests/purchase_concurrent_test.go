package persistence_tests

import (
	"context"
	"testing"
	"uuid"

	"inventory/internal/inventory/app"
	"inventory/internal/inventory/domain"
	inventorymysql "inventory/internal/inventory/infra/mysql"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"
)

func testConcurrentPurchaseAttribution(
	t *testing.T,
	service *app.Service,
	unit uow.UnitOfWorkWithRepositoryProvider[*inventorymysql.RepositoryProvider],
) {
	t.Helper()
	ctx := t.Context()
	inventory, err := service.CreateInventory(ctx, "Холодос для рейда")
	require.NoError(t, err)
	product, err := service.CreateProduct(ctx, "Гречка "+uuid.New().String(), domain.Unit("g"))
	require.NoError(t, err)
	request := app.MealAllocation{
		PlanID: uuid.New(), ItemID: uuid.New(), Revision: uuid.New(), ActorID: uuid.New(),
		ShoppingListID: uuid.New(), InventoryIDs: []uuid.UUID{inventory.ID()},
		Items: []domain.ReservationItem{{ProductID: product.ID(), Quantity: 1000}},
	}
	source := domain.MealPurchaseSource{
		ShoppingListID: request.ShoppingListID, PlanID: request.PlanID, ItemID: request.ItemID,
		Revision: request.Revision, DemandID: uuid.New(),
	}
	require.NoError(t, service.AddStock(ctx, inventory.ID(), product.ID(), 600))
	require.NoError(t, service.AllocateMeal(ctx, request))

	first, second := uuid.New(), uuid.New()
	operations := map[uuid.UUID]int64{first: 250, second: 200}
	results := make(chan error, len(operations))
	for id, quantity := range operations {
		go func() {
			callCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			results <- service.ReplenishStock(
				callCtx, id, inventory.ID(), product.ID(), request.ActorID, quantity, &source,
			)
		}()
	}
	for range operations {
		require.NoError(t, <-results)
	}
	for id := range operations {
		go func() {
			callCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			extension := request
			extension.Extend = true
			extension.ReplenishmentOperationID = id
			results <- service.AllocateMeal(callCtx, extension)
		}()
	}
	for range operations {
		require.NoError(t, <-results)
	}
	stock, err := service.GetStock(ctx, inventory.ID(), product.ID())
	require.NoError(t, err)
	require.EqualValues(t, 1050, stock.Quantity)
	require.EqualValues(t, 1000, stock.ReservedQuantity)

	// The cumulative allocation must contain the original and both new batches.
	require.NoError(t, unit.ExecuteWithRepositoryProvider(ctx, func(p *inventorymysql.RepositoryProvider) error {
		snapshot, changed, err := p.Allocation(ctx).Allocate(request.Revision, request.InventoryIDs, request.Items)
		if err != nil {
			return err
		}
		require.False(t, changed)
		require.EqualValues(t, 3, snapshot.ResultVersion)
		require.Len(t, snapshot.Lines, 3)
		require.EqualValues(t, 600, snapshot.Lines[0].Quantity)
		require.EqualValues(t, 400, snapshot.Lines[1].Quantity+snapshot.Lines[2].Quantity)
		require.NotEqual(t, snapshot.Lines[1].ReservationID, snapshot.Lines[2].ReservationID)
		require.Empty(t, snapshot.Shortages)
		return nil
	}))
}
