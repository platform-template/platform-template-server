package persistence_tests

import (
	"context"
	"testing"
	"uuid"

	"shopping/internal/shopping/app"
	"shopping/internal/shopping/domain"

	"github.com/stretchr/testify/require"
)

func testPurchaseProjectionOrdering(ctx context.Context, t *testing.T, service *app.Service, owner uuid.UUID) {
	t.Helper()
	for _, replenishFirst := range []bool{true, false} {
		name := "allocation before acknowledgement"
		if replenishFirst {
			name = "acknowledgement before allocation"
		}
		t.Run(name, func(t *testing.T) {
			list, err := service.CreateList(ctx, owner, "Закуп на лейт")
			require.NoError(t, err)
			product, inventory := uuid.New(), uuid.New()
			result := app.AllocationResult{
				ActorID:   owner,
				ListID:    list.ID(),
				Source:    domain.Source{MealPlanID: uuid.New(), MealItemID: uuid.New(), Revision: uuid.New()},
				Version:   1,
				Shortages: []app.Shortage{{ProductID: product, Quantity: 400}},
			}
			require.NoError(t, service.RecordShortages(ctx, result))
			demands, err := service.ListDemands(ctx, owner, list.ID())
			require.NoError(t, err)
			require.Len(t, demands, 1)
			demandID := demands[0].Data().ID
			require.ErrorIs(t, service.UpdateManualDemand(ctx, owner, list.ID(), demandID, demands[0].Data().Required),
				domain.ErrAutomaticDemand)
			first := domain.Replenishment{
				OperationID: uuid.New(), InventoryID: inventory, ProductID: product, Quantity: 250,
			}
			second := domain.Replenishment{
				OperationID: uuid.New(), InventoryID: inventory, ProductID: product, Quantity: 200,
			}
			for _, purchase := range []domain.Replenishment{first, second} {
				require.NoError(t, service.ConfirmPurchase(
					ctx, owner, list.ID(), purchase.OperationID, demandID, inventory, purchase.Quantity,
				))
			}
			assertProjection := func(shortage, pending int64) {
				t.Helper()
				demands, err := service.ListDemands(ctx, owner, list.ID())
				require.NoError(t, err)
				require.Len(t, demands, 1)
				require.Equal(t, demandID, demands[0].Data().ID)
				require.EqualValues(t, 450, demands[0].Data().Purchased)
				require.Equal(t, pending, demands[0].Data().Pending)
				require.Equal(t, shortage, demands[0].Remaining())
			}
			assertProjection(400, 450)
			resolution := domain.PurchaseResolution{
				Replenishment: first,
				Allocation: domain.PurchaseAllocation{
					ReservedQuantity: 250, ResultVersion: 2, ReservationID: uuid.New(),
				},
			}
			resolution.DemandID = demandID
			resolution.ListID = list.ID()
			resolution.Source = &result.Source
			bad := resolution
			bad.Allocation.ReservedQuantity = 251
			require.ErrorIs(t, service.ResolvePurchaseAllocation(ctx, bad), domain.ErrInvalidPurchase)
			bad = resolution
			bad.OperationID = uuid.New()
			require.ErrorIs(t, service.ResolvePurchaseAllocation(ctx, bad), domain.ErrDemandConflict)
			bad = resolution
			bad.DemandID = uuid.New()
			require.ErrorIs(t, service.ResolvePurchaseAllocation(ctx, bad), domain.ErrDemandConflict)
			bad = resolution
			wrongSource := result.Source
			wrongSource.Revision = uuid.New()
			bad.Source = &wrongSource
			require.ErrorIs(t, service.ResolvePurchaseAllocation(ctx, bad), domain.ErrDemandConflict)
			if replenishFirst {
				require.NoError(t, service.ConfirmReplenishment(ctx, first))
				require.NoError(t, service.ResolvePurchaseAllocation(ctx, resolution))
				assertProjection(400, 200)
			} else {
				require.NoError(t, service.ResolvePurchaseAllocation(ctx, resolution))
				assertProjection(400, 450)
			}
			partial := result
			partial.Version = 2
			partial.Shortages = []app.Shortage{{ProductID: product, Quantity: 150}}
			require.NoError(t, service.RecordShortages(ctx, partial))
			if !replenishFirst {
				assertProjection(150, 450)
				require.NoError(t, service.ConfirmReplenishment(ctx, first))
			}
			assertProjection(150, 200)
			require.NoError(t, service.ResolvePurchaseAllocation(ctx, resolution))
			bad = resolution
			bad.Allocation.ReservedQuantity = 249
			require.ErrorIs(t, service.ResolvePurchaseAllocation(ctx, bad), domain.ErrDemandConflict)

			final := result
			final.Version = 3
			final.Shortages = nil
			require.NoError(t, service.RecordShortages(ctx, final))
			require.NoError(t, service.RecordShortages(ctx, partial))
			assertProjection(0, 200)
			require.NoError(t, service.ConfirmReplenishment(ctx, second))
			require.NoError(t, service.ConfirmReplenishment(ctx, second))
			assertProjection(0, 0)
			secondResolution := resolution
			secondResolution.Replenishment = second
			secondResolution.DemandID = demandID
			secondResolution.ListID = list.ID()
			secondResolution.Source = &result.Source
			secondResolution.Allocation = domain.PurchaseAllocation{
				ReservedQuantity: 150, ResultVersion: 3, ReservationID: uuid.New(),
			}
			require.NoError(t, service.ResolvePurchaseAllocation(ctx, secondResolution))
			history, err := service.ListPurchases(ctx, owner, list.ID(), demandID)
			require.NoError(t, err)
			require.Len(t, history, 2)
			for _, purchase := range history {
				require.True(t, purchase.Replenished)
				require.NotNil(t, purchase.Allocation)
				if purchase.ID == first.OperationID {
					require.Equal(t, resolution.Allocation, *purchase.Allocation)
				} else {
					require.Equal(t, secondResolution.Allocation, *purchase.Allocation)
				}
			}
		})
	}
}
