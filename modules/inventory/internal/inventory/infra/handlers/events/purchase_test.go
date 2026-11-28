package events

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"uuid"

	"inventory/internal/inventory/app"
	"inventory/internal/inventory/domain"
	mealplannerevents "mealplanner/api/events"
	shoppingevents "shopping/api/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
)

type purchaseAllocator struct {
	ctx         context.Context
	source      *app.MealPurchaseSource
	operationID uuid.UUID
	inventoryID uuid.UUID
	productID   uuid.UUID
	actorID     uuid.UUID
	quantity    int64
	allocation  app.MealAllocation
}

func (a *purchaseAllocator) AllocateMeal(_ context.Context, allocation app.MealAllocation) error {
	a.allocation = allocation
	return nil
}

func (a *purchaseAllocator) CancelMealAllocation(context.Context, domain.AllocationIdentity) error {
	return nil
}

func (a *purchaseAllocator) CompleteMealAllocation(context.Context, domain.AllocationIdentity) error {
	return nil
}

func (a *purchaseAllocator) ReplenishStock(
	ctx context.Context,
	operationID, inventoryID, productID, actorID uuid.UUID,
	quantity int64,
	source *app.MealPurchaseSource,
) error {
	a.ctx = ctx
	a.source = source
	a.operationID = operationID
	a.inventoryID = inventoryID
	a.productID = productID
	a.actorID = actorID
	a.quantity = quantity

	return nil
}

func TestPurchaseConfirmedReplenishesExactlyThePurchaseOperation(t *testing.T) {
	ctx := t.Context()

	purchaseID := uuid.New()
	inventoryID := uuid.New()
	productID := uuid.New()
	papichID := uuid.New()
	shoppingListID := uuid.New()
	planID := uuid.New()
	itemID := uuid.New()
	revision := uuid.New()

	allocator := &purchaseAllocator{}
	handler := NewHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), allocator)

	envelope, err := event.New(ctx, "shopping", "PurchaseConfirmed", &shoppingevents.PurchaseConfirmed{
		PurchaseId:     purchaseID.String(),
		InventoryId:    inventoryID.String(),
		ProductId:      productID.String(),
		ActorId:        papichID.String(),
		Quantity:       7,
		ShoppingListId: shoppingListID.String(),
		MealPlanId:     planID.String(),
		MealItemId:     itemID.String(),
		Revision:       revision.String(),
	})
	require.NoError(t, err)

	require.NoError(t, handler.Handle(ctx, envelope))

	require.Equal(t, purchaseID, allocator.operationID)
	require.Equal(t, inventoryID, allocator.inventoryID)
	require.Equal(t, productID, allocator.productID)
	require.Equal(t, papichID, allocator.actorID)
	require.EqualValues(t, 7, allocator.quantity)
	require.True(t, ctx == allocator.ctx, "transaction context must remain unchanged")

	require.Equal(t, &app.MealPurchaseSource{
		ShoppingListID: shoppingListID,
		PlanID:         planID,
		ItemID:         itemID,
		Revision:       revision,
	}, allocator.source)
}

func TestManualPurchaseHasNoMealSource(t *testing.T) {
	ctx := t.Context()
	allocator := &purchaseAllocator{}
	handler := NewHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), allocator)

	envelope, err := event.New(ctx, "shopping", "PurchaseConfirmed", &shoppingevents.PurchaseConfirmed{
		PurchaseId:  uuid.New().String(),
		InventoryId: uuid.New().String(),
		ProductId:   uuid.New().String(),
		ActorId:     uuid.New().String(),
		Quantity:    322,
	})
	require.NoError(t, err)

	require.NoError(t, handler.Handle(ctx, envelope))

	require.Nil(t, allocator.source)
}

func TestMealPlanningExtensionUsesAdditionalReservation(t *testing.T) {
	ctx := t.Context()
	allocator := &purchaseAllocator{}
	handler := NewHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), allocator)
	planID, itemID, revision, actorID, listID, inventoryID, productID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	envelope, err := event.New(
		ctx,
		mealPlannerProducer,
		"MealPlanningRequested",
		&mealplannerevents.MealPlanningRequested{
			PlanId:         planID.String(),
			ItemId:         itemID.String(),
			Revision:       revision.String(),
			ActorId:        actorID.String(),
			ShoppingListId: listID.String(),
			InventoryIds:   []string{inventoryID.String()},
			Ingredients: []*mealplannerevents.MealIngredient{
				{ProductId: productID.String(), Quantity: 250},
			},
			ExtendReservation: true,
		},
	)
	require.NoError(t, err)

	require.NoError(t, handler.Handle(ctx, envelope))
	require.True(t, allocator.allocation.Extend)
	require.Equal(t, planID, allocator.allocation.PlanID)
	require.Equal(t, []domain.ReservationItem{{ProductID: productID, Quantity: 250}}, allocator.allocation.Items)
}
