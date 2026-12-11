package mysql_tests

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"
	"uuid"

	inventoryevents "inventory/api/events"
	"inventory/internal/inventory/app"
	"inventory/internal/inventory/domain"
	inventorymysql "inventory/internal/inventory/infra/mysql"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
)

func TestWeeklyAllocationPurchaseAndTerminalRoutes(t *testing.T) {
	service, _ := newOutboxService(t)
	const consume = "consume"
	for _, terminal := range []string{"cancel", consume} {
		t.Run(terminal, func(t *testing.T) {
			ctx := t.Context()
			owner := uuid.New()
			inventory, err := service.CreateOwnedInventory(ctx, owner, "Weekly inventory")
			require.NoError(t, err)
			product, err := service.CreateProduct(ctx, "Weekly product "+uuid.New().String(), domain.Unit("g"))
			require.NoError(t, err)
			request := app.MealAllocation{
				PlanID:       uuid.New(),
				ItemID:       uuid.New(),
				Revision:     uuid.New(),
				ActorID:      owner,
				WeekStart:    "2026-12-07",
				InventoryIDs: []uuid.UUID{inventory.ID()},
				Items: []domain.ReservationItem{
					{
						ProductID: product.ID(),
						Quantity:  5,
					},
				},
			}
			require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), inventory.ID(), product.ID(), 3))
			require.NoError(t, service.AllocateMeal(ctx, request))
			source := domain.MealPurchaseSource{
				ShoppingListID: uuid.New(),
				DemandID:       uuid.New(),
				PlanID:         request.PlanID,
				ItemID:         request.ItemID,
				Revision:       request.Revision,
			}
			operation := uuid.New()
			require.NoError(t, service.ReplenishStock(ctx, operation, inventory.ID(), product.ID(), owner, 2, &source))
			retry := request
			retry.Extend = true
			retry.ReplenishmentOperationID = operation
			retry.ShoppingListID = uuid.New()
			require.ErrorIs(t, service.AllocateMeal(ctx, retry), domain.ErrAllocationConflict)
			retry.ShoppingListID = source.ShoppingListID
			retry.WeekStart = "2026-12-14"
			require.ErrorIs(t, service.AllocateMeal(ctx, retry), domain.ErrAllocationConflict)
			retry.WeekStart = request.WeekStart
			retry.ActorID = uuid.New()
			require.NoError(t, service.AllocateMeal(ctx, retry))
			require.NoError(t, service.AllocateMeal(ctx, retry))
			stock, err := service.GetStock(app.WithTrustedInternal(ctx), inventory.ID(), product.ID())
			require.NoError(t, err)
			require.EqualValues(t, 5, stock.ReservedQuantity)
			identity := domain.AllocationIdentity{
				Revision:     request.Revision,
				ActorID:      owner,
				PlanID:       request.PlanID,
				ItemID:       request.ItemID,
				InventoryIDs: request.InventoryIDs,
				WeekStart:    request.WeekStart,
			}
			if terminal == consume {
				require.NoError(t, service.CompleteMealAllocation(ctx, identity))
			} else {
				require.NoError(t, service.CancelMealAllocation(ctx, identity))
			}
			stock, err = service.GetStock(app.WithTrustedInternal(ctx), inventory.ID(), product.ID())
			require.NoError(t, err)
			require.Zero(t, stock.ReservedQuantity)
			if terminal == consume {
				require.Zero(t, stock.Quantity)
			} else {
				require.EqualValues(t, 5, stock.Quantity)
			}
			assertWeeklyAllocationEvents(t, request)
		})
	}
}

func assertWeeklyAllocationEvents(t *testing.T, request app.MealAllocation) {
	t.Helper()
	ctx := t.Context()
	rows, err := client.QueryContext(ctx, "test.weekly.outbox", "SELECT payload FROM event_outbox ORDER BY id")
	require.NoError(t, err)
	defer rows.Close()
	completed, terminalEvents := 0, 0
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		envelope, err := event.Unmarshal(raw)
		require.NoError(t, err)
		switch envelope.Type() {
		case "AllocationCompleted":
			var payload inventoryevents.AllocationCompleted
			require.NoError(t, envelope.UnmarshalPayload(&payload))
			if payload.Revision == request.Revision.String() {
				completed++
				require.Empty(t, payload.ShoppingListId)
				require.Equal(t, request.WeekStart, payload.WeekStart)
			}
		case "AllocationConsumed":
			var payload inventoryevents.AllocationConsumed
			require.NoError(t, envelope.UnmarshalPayload(&payload))
			if payload.Revision == request.Revision.String() {
				terminalEvents++
				require.Empty(t, payload.ShoppingListId)
				require.Equal(t, request.WeekStart, payload.WeekStart)
			}
		case "AllocationCancelled":
			var payload inventoryevents.AllocationCancelled
			require.NoError(t, envelope.UnmarshalPayload(&payload))
			if payload.Revision == request.Revision.String() {
				terminalEvents++
				require.Empty(t, payload.ShoppingListId)
				require.Equal(t, request.WeekStart, payload.WeekStart)
			}
		}
	}
	require.NoError(t, rows.Err())
	require.Equal(t, 2, completed)
	require.Equal(t, 1, terminalEvents)
}

func TestLegacyAllocationIdentityHashesRemainCompatible(t *testing.T) {
	_, unit := newOutboxService(t)
	ctx := t.Context()
	// This reproduces the exact pre-WeekStart serialized fields and field order.
	type oldIdentity struct {
		Revision       uuid.UUID
		ActorID        uuid.UUID
		PlanID         uuid.UUID
		ItemID         uuid.UUID
		ShoppingListID uuid.UUID
		InventoryIDs   []uuid.UUID
	}
	for _, actorBound := range []bool{false, true} {
		identity := domain.AllocationIdentity{
			Revision:       uuid.New(),
			ActorID:        uuid.New(),
			PlanID:         uuid.New(),
			ItemID:         uuid.New(),
			ShoppingListID: uuid.New(),
			InventoryIDs:   []uuid.UUID{uuid.New()},
		}
		old := oldIdentity{
			Revision:       identity.Revision,
			PlanID:         identity.PlanID,
			ItemID:         identity.ItemID,
			ShoppingListID: identity.ShoppingListID,
			InventoryIDs:   identity.InventoryIDs,
		}
		if actorBound {
			old.ActorID = identity.ActorID
		}
		raw, err := json.Marshal(old)
		require.NoError(t, err)
		hash := sha256.Sum256(raw)
		_, err = client.ExecContext(
			ctx, "test.legacy.identity", "INSERT INTO allocation_identities (revision,identity_hash) VALUES (?,?)",
			identity.Revision[:], hash[:],
		)
		require.NoError(t, err)
		bind := func() error {
			callCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			return unit.ExecuteWithRepositoryProvider(callCtx, func(p *inventorymysql.RepositoryProvider) error {
				return p.Allocation(callCtx).BindIdentity(identity)
			})
		}
		require.NoError(t, bind())
		identity.ActorID = uuid.New()
		require.NoError(t, bind())
	}
}
