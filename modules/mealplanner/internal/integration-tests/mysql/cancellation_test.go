package mysql_tests

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
	"uuid"

	inventoryevents "inventory/api/events"
	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"
	handler "mealplanner/internal/mealplanner/infra/handlers/events"
	mealdb "mealplanner/internal/mealplanner/infra/mysql"
	shoppingevents "shopping/api/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
)

func TestPurchaseRetry(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	client, unit, service := f.client, f.unit, f.service
	owner := uuid.New()
	planID := f.createPlan(t, owner)
	product, inventoryID, list, revision := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	item, err := domain.NewItem(domain.ItemData{
		ID: uuid.New(), PlanID: planID, Kind: domain.Product, ScheduledAt: time.Now(),
		Ingredients: []domain.Ingredient{{ProductID: product, Quantity: 2}}, InventoryIDs: []uuid.UUID{inventoryID},
		ShoppingListID: list, Revision: revision,
	})
	require.NoError(t, err)
	require.NoError(t, unit.ExecuteWithRepositoryProvider(ctx, func(p *mealdb.RepositoryProvider) error {
		return p.Item(ctx).Create(item)
	}))
	require.NoError(t, service.ApplyAllocation(ctx, app.AllocationResult{
		PlanID:         planID,
		ItemID:         item.Data().ID,
		Revision:       revision,
		ActorID:        owner,
		ShoppingListID: list,
		Version:        1,
		Allocations: []domain.AllocationLine{
			{InventoryID: inventoryID, ReservationID: uuid.New(), ProductID: product, Quantity: 1},
		},
		Shortages: []domain.Ingredient{{ProductID: product, Quantity: 1}},
	}))
	data := item.Data()
	wrapped, err := handler.WithInbox(
		handler.NewHandler(slog.Default(), service),
		unit,
		"purchase-retry-test-"+uuid.New().String(),
	)
	require.NoError(t, err)
	var before, after int
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", `SELECT COUNT(*) FROM event_outbox`).Scan(&before),
	)
	purchase := &shoppingevents.PurchaseConfirmed{
		ActorId:        owner.String(),
		ShoppingListId: data.ShoppingListID.String(),
		MealPlanId:     data.PlanID.String(),
		MealItemId:     data.ID.String(),
		Revision:       data.Revision.String(),
	}

	purchaseEnvelope, err := event.New(ctx, "shopping", "PurchaseConfirmed", purchase)
	require.NoError(t, err)
	require.NoError(t, wrapped.Handle(ctx, purchaseEnvelope))

	beforeRetry, _, err := mealdb.NewRepositoryProvider(client).
		Item(ctx).Get(data.PlanID, data.ID)
	require.NoError(t, err)
	require.Equal(t, domain.Missing, beforeRetry.Data().State)

	replenished := &inventoryevents.StockReplenished{
		OperationId:    uuid.New().String(),
		InventoryId:    inventoryID.String(),
		ProductId:      product.String(),
		Quantity:       1,
		ActorId:        owner.String(),
		ShoppingListId: data.ShoppingListID.String(),
		MealPlanId:     data.PlanID.String(),
		MealItemId:     data.ID.String(),
		Revision:       data.Revision.String(),
	}

	envelope, err := event.New(ctx, "inventory", "StockReplenished", replenished)
	require.NoError(t, err)
	require.NoError(t, wrapped.Handle(ctx, envelope))
	require.NoError(t, wrapped.Handle(ctx, envelope))
	stored, _, err := mealdb.NewRepositoryProvider(client).Item(ctx).Get(data.PlanID, data.ID)
	require.NoError(t, err)
	require.Equal(t, domain.Missing, stored.Data().State)
	require.Equal(t, data.Revision, stored.Data().Revision)
	secondReservation := uuid.New()
	allocation := &inventoryevents.AllocationCompleted{
		ActorId:        owner.String(),
		PlanId:         data.PlanID.String(),
		ItemId:         data.ID.String(),
		Revision:       data.Revision.String(),
		ShoppingListId: data.ShoppingListID.String(), ResultVersion: 2,
		Allocations: []*inventoryevents.AllocationLine{
			{
				InventoryId: inventoryID.String(), ReservationId: stored.Data().Allocations[0].ReservationID.String(),
				ProductId: product.String(), Quantity: 1,
			},
			{
				InventoryId:   inventoryID.String(),
				ReservationId: secondReservation.String(),
				ProductId:     product.String(),
				Quantity:      1,
			},
		},
	}
	allocationEnvelope, err := event.New(ctx, "inventory", "AllocationCompleted", allocation)
	require.NoError(t, err)
	require.NoError(t, wrapped.Handle(ctx, allocationEnvelope))
	stored, _, err = mealdb.NewRepositoryProvider(client).Item(ctx).Get(data.PlanID, data.ID)
	require.NoError(t, err)
	require.Equal(t, domain.Ready, stored.Data().State)
	require.Len(t, stored.Data().Allocations, 2)
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", `SELECT COUNT(*) FROM event_outbox`).Scan(&after),
	)
	require.Equal(t, before+3, after)
}

func TestCancellationInbox(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	client, unit, service := f.client, f.unit, f.service
	owner := uuid.New()
	item := f.scheduledDish(t, owner)
	d := item.Data()
	require.NoError(t, service.ApplyAllocation(ctx, app.AllocationResult{
		PlanID:         d.PlanID,
		ItemID:         d.ID,
		Revision:       d.Revision,
		ActorID:        owner,
		ShoppingListID: d.ShoppingListID,
		Version:        1,
		Allocations: []domain.AllocationLine{
			{
				InventoryID:   d.InventoryIDs[0],
				ReservationID: uuid.New(),
				ProductID:     d.Ingredients[0].ProductID,
				Quantity:      3,
			},
		},
		Shortages: []domain.Ingredient{{ProductID: d.Ingredients[0].ProductID, Quantity: 2}},
	}))
	data := item.Data()
	require.ErrorIs(t, service.CancelItem(ctx, uuid.New(), data.PlanID, data.ID), domain.ErrPlanNotFound)
	failure := errors.New("cancel rollback")
	operationCtx, done := context.WithCancel(ctx)
	err := unit.ExecuteWithRepositoryProvider(operationCtx, func(_ *mealdb.RepositoryProvider) error {
		if err := service.CancelItem(operationCtx, owner, data.PlanID, data.ID); err != nil {
			return err
		}
		return failure
	})
	done()
	require.ErrorIs(t, err, failure)
	stored, _, err := mealdb.NewRepositoryProvider(client).Item(ctx).Get(data.PlanID, data.ID)
	require.NoError(t, err)
	require.Equal(t, domain.Missing, stored.Data().State)
	var before, after int
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", `SELECT COUNT(*) FROM event_outbox`).Scan(&before),
	)
	require.NoError(t, service.CancelItem(ctx, owner, data.PlanID, data.ID))
	require.NoError(t, service.CancelItem(ctx, owner, data.PlanID, data.ID))
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", `SELECT COUNT(*) FROM event_outbox`).Scan(&after),
	)
	require.Equal(t, before+2, after)
	stored, _, err = mealdb.NewRepositoryProvider(client).Item(ctx).Get(data.PlanID, data.ID)
	require.NoError(t, err)
	require.Equal(t, domain.Cancelling, stored.Data().State)
	wrapped, err := handler.WithInbox(
		handler.NewHandler(slog.Default(), service),
		unit,
		"cancel-test-"+uuid.New().String(),
	)
	require.NoError(t, err)
	shopping := &shoppingevents.ShortagesCancelled{
		ActorId:        owner.String(),
		PlanId:         data.PlanID.String(),
		ItemId:         data.ID.String(),
		Revision:       data.Revision.String(),
		ShoppingListId: data.ShoppingListID.String(),
	}
	first, err := event.New(ctx, "shopping", "ShortagesCancelled", shopping)
	require.NoError(t, err)
	require.NoError(t, wrapped.Handle(ctx, first))
	require.NoError(t, wrapped.Handle(ctx, first))
	stored, _, err = mealdb.NewRepositoryProvider(client).Item(ctx).Get(data.PlanID, data.ID)
	require.NoError(t, err)
	require.Equal(t, domain.Cancelling, stored.Data().State)
	require.True(t, stored.Data().ShoppingCancellationConfirmed)
	inventory := &inventoryevents.AllocationCancelled{
		ActorId:        owner.String(),
		PlanId:         data.PlanID.String(),
		ItemId:         data.ID.String(),
		Revision:       data.Revision.String(),
		ShoppingListId: data.ShoppingListID.String(),
	}
	second, err := event.New(ctx, "inventory", "AllocationCancelled", inventory)
	require.NoError(t, err)
	require.NoError(t, wrapped.Handle(ctx, second))
	require.NoError(t, wrapped.Handle(ctx, second))
	stored, _, err = mealdb.NewRepositoryProvider(client).Item(ctx).Get(data.PlanID, data.ID)
	require.NoError(t, err)
	require.Equal(t, domain.Cancelled, stored.Data().State)
	require.True(t, stored.Data().InventoryCancellationConfirmed)
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", `SELECT COUNT(*) FROM event_outbox`).Scan(&after),
	)
	require.Equal(t, before+3, after)
}
