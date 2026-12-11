//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"e2e/internal/helpers"
)

// Extend the legacy response projections locally so existing equality assertions
// continue to check exactly the fields their scenarios depend on.
type configuredPlanView struct {
	helpers.MealPlanView
	InventoryIDs []string
	TimeZone     string
}

type weeklyMealView struct {
	helpers.CalendarItemView
	Revision       string
	InventoryIDs   []string
	ShoppingListID string
	Ingredients    []helpers.Shortage
	Shortages      []helpers.Shortage
	Allocations    []struct {
		helpers.AllocationView
		ReservationID string
	}
}

func TestConfiguredPlanWeeklyShoppingLists(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	owner := suite.CreateUser(ctx, t, "Weekly cook")
	c.GrantModules(ctx, t, admin, owner, "inventory", "mealplanner", "shopping")
	product := c.CreateProduct(ctx, t, admin, "Weekly rice")
	otherProduct := c.CreateProduct(ctx, t, admin, "Weekly vegetables")
	firstInventory := c.CreateResource(
		ctx, t, owner, helpers.InventoriesPath,
		map[string]string{"name": "Original fridge"},
	)
	secondInventory := c.CreateResource(
		ctx, t, owner, helpers.InventoriesPath,
		map[string]string{"name": "New fridge"},
	)
	stockPath := func(inventory, productID string) string {
		return helpers.InventoriesPath + "/" + inventory + "/stocks/" + productID
	}
	c.CreateStock(ctx, t, owner, stockPath(firstInventory, product), 40)
	c.CreateStock(ctx, t, owner, stockPath(secondInventory, product), 100)

	const zone = "Europe/Vienna"
	plan := helpers.DecodeJSON[configuredPlanView](t, c.Expect(
		ctx, t, owner, http.MethodPost, helpers.PlansPath,
		map[string]any{
			"name":         "Configured weekly plan",
			"inventoryIds": []string{firstInventory},
			"timeZone":     zone,
		},
		http.StatusCreated,
	))
	require.NotEmpty(t, plan.ID)
	require.Equal(t, zone, plan.TimeZone)
	require.Equal(t, []string{firstInventory}, plan.InventoryIDs)
	planPath := helpers.PlansPath + "/" + plan.ID
	require.Equal(t, plan, helpers.GetJSON[configuredPlanView](ctx, t, c, owner, planPath))
	itemsPath := planPath + "/items"

	// Sunday UTC is already Monday in the configured time zone.
	start := time.Date(2030, time.January, 6, 23, 30, 0, 0, time.UTC)
	schedule := func(productID string, quantity int64, at time.Time, inventoryID string) weeklyMealView {
		t.Helper()
		raw := c.Expect(
			ctx, t, owner, http.MethodPost, itemsPath,
			map[string]any{
				"kind":        "product",
				"productId":   productID,
				"quantity":    quantity,
				"scheduledAt": at,
			},
			http.StatusCreated,
		)
		item := helpers.DecodeJSON[weeklyMealView](t, raw)
		require.NotContains(t, helpers.DecodeJSON[map[string]any](t, raw), "shoppingListId")
		require.NotEmpty(t, item.ID)
		require.NotEmpty(t, item.Revision)
		require.Equal(t, plan.ID, item.PlanID)
		require.Equal(t, []string{inventoryID}, item.InventoryIDs)
		require.True(t, at.Equal(item.ScheduledAt))
		return item
	}

	// Fully stocked meals do not create a shopping list. Cancellation must also
	// finish successfully with no list assigned, and release the original stock.
	ready := schedule(product, 10, start, firstInventory)
	readyPath := itemsPath + "/" + ready.ID
	waitWeeklyUnboundState(ctx, t, c, owner, readyPath, "ready")
	beforeShortages := helpers.GetJSON[helpers.ShoppingListView](
		ctx, t, c, owner, helpers.ShoppingListsPath,
	)
	require.Empty(t, beforeShortages.Lists)
	c.Expect(ctx, t, owner, http.MethodPost, readyPath+"/cancellation", nil, http.StatusNoContent)
	waitWeeklyUnboundState(ctx, t, c, owner, readyPath, "cancelled")
	helpers.WaitEqual(ctx, t, c, owner, stockPath(firstInventory, product), helpers.StockView{
		Quantity:  40,
		Available: 40,
	})
	afterCancellation := helpers.GetJSON[helpers.ShoppingListView](
		ctx, t, c, owner, helpers.ShoppingListsPath,
	)
	require.Empty(t, afterCancellation.Lists)

	first := schedule(product, 100, start, firstInventory)
	first = waitWeeklyBoundShortage(ctx, t, c, owner, itemsPath+"/"+first.ID)
	sameWeek := schedule(otherProduct, 20, start.Add(12*time.Hour), firstInventory)
	sameWeek = waitWeeklyBoundShortage(ctx, t, c, owner, itemsPath+"/"+sameWeek.ID)
	require.Equal(t, first.ShoppingListID, sameWeek.ShoppingListID)
	firstListPath := helpers.ShoppingListsPath + "/" + first.ShoppingListID
	require.Equal(t, "Покупки на 07.01–13.01.2030",
		helpers.GetJSON[helpers.ResourceView](ctx, t, c, owner, firstListPath).Name)

	firstPath := itemsPath + "/" + first.ID
	var reservationID string
	c.WaitJSON(ctx, t, owner, firstPath, func(a *assert.CollectT, data []byte) {
		item := helpers.DecodeJSON[weeklyMealView](a, data)
		require.Equal(a, "missing", item.State)
		require.Equal(a, []string{firstInventory}, item.InventoryIDs)
		require.Equal(a, first.ShoppingListID, item.ShoppingListID)
		require.Equal(a, []helpers.Shortage{
			{
				ProductID: product,
				Quantity:  60,
			},
		}, item.Shortages)
		require.Len(a, item.Allocations, 1)
		require.Equal(a, firstInventory, item.Allocations[0].InventoryID)
		require.EqualValues(a, 40, item.Allocations[0].Quantity)
		require.NotEmpty(a, item.Allocations[0].ReservationID)
		reservationID = item.Allocations[0].ReservationID
	})
	firstDemandsPath := firstListPath + "/demands"
	var firstDemandID string
	c.WaitJSON(ctx, t, owner, firstDemandsPath, func(a *assert.CollectT, data []byte) {
		demands := helpers.DecodeJSON[helpers.DemandList](a, data).Demands
		require.Len(a, demands, 2)
		for _, demand := range demands {
			require.True(a, demand.Automatic)
			require.False(a, demand.Cancelled)
			if demand.ProductID == product {
				require.Equal(a, new(int64(60)), demand.Remaining)
				firstDemandID = demand.ID
			}
		}
		require.NotEmpty(a, firstDemandID)
	})

	c.Expect(
		ctx, t, owner, http.MethodPut, planPath+"/inventories",
		map[string]any{"inventoryIds": []string{secondInventory}},
		http.StatusNoContent,
	)
	updatedPlan := helpers.GetJSON[configuredPlanView](ctx, t, c, owner, planPath)
	require.Equal(t, []string{secondInventory}, updatedPlan.InventoryIDs)
	require.Equal(t, zone, updatedPlan.TimeZone)
	unchanged := helpers.GetJSON[weeklyMealView](ctx, t, c, owner, firstPath)
	require.Equal(t, first.Revision, unchanged.Revision)
	require.Equal(t, []string{firstInventory}, unchanged.InventoryIDs)
	require.Equal(t, first.ShoppingListID, unchanged.ShoppingListID)
	require.Equal(t, []string{firstInventory},
		helpers.GetJSON[weeklyMealView](ctx, t, c, owner, itemsPath+"/"+sameWeek.ID).InventoryIDs)

	nextWeek := schedule(otherProduct, 30, start.AddDate(0, 0, 7), secondInventory)
	nextWeek = waitWeeklyBoundShortage(ctx, t, c, owner, itemsPath+"/"+nextWeek.ID)
	require.NotEqual(t, first.ShoppingListID, nextWeek.ShoppingListID)
	nextListPath := helpers.ShoppingListsPath + "/" + nextWeek.ShoppingListID
	require.Equal(t, "Покупки на 14.01–20.01.2030",
		helpers.GetJSON[helpers.ResourceView](ctx, t, c, owner, nextListPath).Name)
	c.WaitJSON(ctx, t, owner, nextListPath+"/demands", func(a *assert.CollectT, data []byte) {
		demands := helpers.DecodeJSON[helpers.DemandList](a, data).Demands
		require.Len(a, demands, 1)
		require.Equal(a, otherProduct, demands[0].ProductID)
		require.Equal(a, new(int64(30)), demands[0].Remaining)
		require.False(a, demands[0].Cancelled)
	})

	// A time-only PATCH into an unused week replaces the old revision while retaining
	// the original inventory snapshot, even after the plan's settings changed.
	movedAt := start.AddDate(0, 0, 14)
	c.Expect(
		ctx, t, owner, http.MethodPatch, firstPath,
		map[string]any{"scheduledAt": movedAt},
		http.StatusNoContent,
	)
	var moved weeklyMealView
	c.WaitJSON(ctx, t, owner, firstPath, func(a *assert.CollectT, data []byte) {
		item := helpers.DecodeJSON[weeklyMealView](a, data)
		require.Equal(a, first.ID, item.ID)
		require.NotEqual(a, first.Revision, item.Revision)
		require.True(a, movedAt.Equal(item.ScheduledAt))
		require.Equal(a, "missing", item.State)
		require.Equal(a, []string{firstInventory}, item.InventoryIDs)
		require.Equal(a, []helpers.Shortage{
			{
				ProductID: product,
				Quantity:  100,
			},
		}, item.Ingredients)
		require.Equal(a, []helpers.Shortage{
			{
				ProductID: product,
				Quantity:  60,
			},
		}, item.Shortages)
		require.NotEmpty(a, item.ShoppingListID)
		require.NotEqual(a, first.ShoppingListID, item.ShoppingListID)
		require.NotEqual(a, nextWeek.ShoppingListID, item.ShoppingListID)
		require.Len(a, item.Allocations, 1)
		require.Equal(a, firstInventory, item.Allocations[0].InventoryID)
		require.EqualValues(a, 40, item.Allocations[0].Quantity)
		require.NotEmpty(a, item.Allocations[0].ReservationID)
		require.NotEqual(a, reservationID, item.Allocations[0].ReservationID)
		moved = item
	})
	c.WaitJSON(ctx, t, owner, firstDemandsPath, func(a *assert.CollectT, data []byte) {
		demands := helpers.DecodeJSON[helpers.DemandList](a, data).Demands
		require.Len(a, demands, 2)
		for _, demand := range demands {
			if demand.ID == firstDemandID {
				require.True(a, demand.Cancelled)
				require.Equal(a, new(int64(0)), demand.Remaining)
			} else {
				require.Equal(a, otherProduct, demand.ProductID)
				require.False(a, demand.Cancelled)
				require.Equal(a, new(int64(20)), demand.Remaining)
			}
		}
	})
	movedListPath := helpers.ShoppingListsPath + "/" + moved.ShoppingListID
	require.Equal(t, "Покупки на 21.01–27.01.2030",
		helpers.GetJSON[helpers.ResourceView](ctx, t, c, owner, movedListPath).Name)
	c.WaitJSON(ctx, t, owner, movedListPath+"/demands", func(a *assert.CollectT, data []byte) {
		demands := helpers.DecodeJSON[helpers.DemandList](a, data).Demands
		require.Len(a, demands, 1)
		require.Equal(a, product, demands[0].ProductID)
		require.True(a, demands[0].Automatic)
		require.False(a, demands[0].Cancelled)
		require.Equal(a, new(int64(60)), demands[0].Remaining)
	})
	helpers.WaitEqual(ctx, t, c, owner, stockPath(firstInventory, product), helpers.StockView{
		Quantity:         40,
		ReservedQuantity: 40,
		Available:        0,
	})
	helpers.WaitEqual(ctx, t, c, owner, stockPath(secondInventory, product), helpers.StockView{
		Quantity:  100,
		Available: 100,
	})
	lists := helpers.GetJSON[helpers.ShoppingListView](ctx, t, c, owner, helpers.ShoppingListsPath)
	require.Len(t, lists.Lists, 3)
	var ids []string
	for _, list := range lists.Lists {
		ids = append(ids, list.ID)
		require.Equal(t, "owner", list.Role)
	}
	require.ElementsMatch(
		t,
		[]string{first.ShoppingListID, nextWeek.ShoppingListID, moved.ShoppingListID},
		ids,
	)
}

func waitWeeklyUnboundState(
	ctx context.Context, t *testing.T, c helpers.HTTP, owner helpers.User, path, state string,
) {
	t.Helper()
	c.WaitJSON(ctx, t, owner, path, func(a *assert.CollectT, data []byte) {
		item := helpers.DecodeJSON[weeklyMealView](a, data)
		require.Equal(a, state, item.State)
		require.Empty(a, item.ShoppingListID)
		require.NotContains(a, helpers.DecodeJSON[map[string]any](a, data), "shoppingListId")
	})
}

func waitWeeklyBoundShortage(
	ctx context.Context, t *testing.T, c helpers.HTTP, owner helpers.User, path string,
) weeklyMealView {
	t.Helper()
	var result weeklyMealView
	c.WaitJSON(ctx, t, owner, path, func(a *assert.CollectT, data []byte) {
		item := helpers.DecodeJSON[weeklyMealView](a, data)
		require.Equal(a, "missing", item.State)
		require.NotEmpty(a, item.ShoppingListID)
		result = item
	})
	return result
}
