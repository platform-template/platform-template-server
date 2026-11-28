package persistence_tests

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"inventory/internal/inventory/app"
	"inventory/internal/inventory/domain"
	inventorymysql "inventory/internal/inventory/infra/mysql"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"
)

func testPurchaseAttribution(
	t *testing.T,
	service *app.Service,
	unit uow.UnitOfWorkWithRepositoryProvider[*inventorymysql.RepositoryProvider],
) {
	t.Helper()
	const consume = "consume"
	for _, terminal := range []string{"cancel", consume} {
		t.Run(terminal, func(t *testing.T) {
			ctx := t.Context()
			inventory, err := service.CreateInventory(ctx, "Холодос для хайграунда")
			require.NoError(t, err)
			product, err := service.CreateProduct(ctx, "Рис "+uuid.New().String(), domain.Unit("g"))
			require.NoError(t, err)
			identity := domain.AllocationIdentity{
				Revision: uuid.New(), ActorID: uuid.New(), PlanID: uuid.New(), ItemID: uuid.New(),
				ShoppingListID: uuid.New(), InventoryIDs: []uuid.UUID{inventory.ID()},
			}
			source := domain.MealPurchaseSource{
				ShoppingListID: identity.ShoppingListID, PlanID: identity.PlanID,
				ItemID: identity.ItemID, Revision: identity.Revision, DemandID: uuid.New(),
			}
			items := []domain.ReservationItem{{ProductID: product.ID(), Quantity: 1000}}
			execute := func(fn func(domain.AllocationRepository) error) error {
				callCtx, cancel := context.WithCancel(ctx)
				defer cancel()
				return unit.ExecuteWithRepositoryProvider(callCtx, func(p *inventorymysql.RepositoryProvider) error {
					return fn(p.Allocation(callCtx))
				})
			}
			assertStock := func(quantity, reserved int64) {
				t.Helper()
				stock, err := service.GetStock(ctx, inventory.ID(), product.ID())
				require.NoError(t, err)
				require.Equal(t, quantity, stock.Quantity)
				require.Equal(t, reserved, stock.ReservedQuantity)
			}
			require.NoError(t, service.AddStock(ctx, inventory.ID(), product.ID(), 600))
			var initial domain.AllocationResult
			require.NoError(t, execute(func(repo domain.AllocationRepository) error {
				if err := repo.BindIdentity(identity); err != nil {
					return err
				}
				var err error
				initial, _, err = repo.Allocate(identity.Revision, identity.InventoryIDs, items)
				return err
			}))
			require.Len(t, initial.Lines, 1)
			require.EqualValues(t, 400, initial.Shortages[0].Quantity)
			first, second := uuid.New(), uuid.New()
			replenish := func(id uuid.UUID, quantity int64, src *domain.MealPurchaseSource) error {
				return service.ReplenishStock(ctx, id, inventory.ID(), product.ID(), identity.ActorID, quantity, src)
			}
			// Both purchases physically arrive before allocation; deliver in reverse order.
			require.NoError(t, replenish(second, 200, &source))
			require.NoError(t, replenish(first, 250, &source))
			require.NoError(t, replenish(first, 250, &source))
			foreign := source
			foreign.DemandID = uuid.New()
			require.ErrorIs(t, replenish(first, 250, &foreign), domain.ErrAllocationConflict)
			require.ErrorIs(t, replenish(first, 251, &source), domain.ErrInvalidStock)
			assertStock(1050, 600)

			var snapshot domain.AllocationResult
			var attribution *domain.PurchaseAllocation
			extend := func(id uuid.UUID, target domain.AllocationIdentity, rollback error) error {
				return execute(func(repo domain.AllocationRepository) error {
					var err error
					snapshot, attribution, err = repo.ExtendForPurchase(target, items, id, false)
					if err != nil {
						return err
					}
					return rollback
				})
			}
			wrong := identity
			wrong.Revision = uuid.New()
			require.ErrorIs(t, extend(first, wrong, nil), domain.ErrAllocationConflict)
			require.ErrorIs(t, extend(uuid.New(), identity, nil), domain.ErrAllocationConflict)
			failure := errors.New("rollback attribution")
			require.ErrorIs(t, extend(second, identity, failure), failure)
			assertStock(1050, 600)
			require.NoError(t, extend(second, identity, nil))
			require.NotNil(t, attribution)
			require.Equal(t, second, attribution.OperationID)
			require.EqualValues(t, 200, attribution.ReservedQuantity)
			require.EqualValues(t, 2, attribution.ResultVersion)
			batch := attribution.ReservationID
			require.NotEqual(t, uuid.Nil(), batch)
			require.Equal(t, initial.Lines[0], snapshot.Lines[0])
			require.NoError(t, extend(first, identity, nil))
			require.NotNil(t, attribution)
			require.Equal(t, first, attribution.OperationID)
			require.EqualValues(t, 200, attribution.ReservedQuantity)
			require.EqualValues(t, 3, attribution.ResultVersion)
			require.NotEqual(t, batch, attribution.ReservationID)
			require.Equal(t, initial.Lines[0], snapshot.Lines[0])
			require.Empty(t, snapshot.Shortages)
			assertStock(1050, 1000)
			require.NoError(t, extend(first, identity, nil))
			require.Nil(t, attribution)
			require.NoError(t, execute(func(repo domain.AllocationRepository) error {
				if terminal == consume {
					_, err := repo.Consume(identity.Revision)
					return err
				}
				_, err := repo.Cancel(identity.Revision)
				return err
			}))
			late := uuid.New()
			require.NoError(t, replenish(late, 10, &source))
			require.NoError(t, extend(late, identity, nil))
			require.NotNil(t, attribution)
			require.Zero(t, attribution.ReservedQuantity)
			require.Equal(t, uuid.Nil(), attribution.ReservationID)
			if terminal == consume {
				assertStock(60, 0)
			} else {
				assertStock(1060, 0)
			}
		})
	}
}
