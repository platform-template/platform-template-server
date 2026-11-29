//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMealMultipleProductShortages(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Cook")
	c := newSystemHTTP(ctx, t)
	c.grantModules(ctx, t, admin, owner, "inventory", "recipes", "mealplanner", "shopping")
	createProduct := func(name string) string {
		return decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
			map[string]string{"name": name + " " + uuid.NewString(), "unit": "g"}, 201)).ID
	}
	rice, vegetables := createProduct("Rice"), createProduct("Vegetables")
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Stock"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Shopping"})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "Plan"})
	recipe := c.createResource(ctx, t, owner, recipesPath, map[string]any{
		"name": "Rice and vegetables", "description": "", "instructions": "Cook", "servings": 1,
		"ingredients": []map[string]any{
			{"productId": rice, "quantity": 1000}, {"productId": vegetables, "quantity": 100},
		},
	})
	stockPath := func(product string) string { return inventoriesPath + "/" + inventory + "/stocks/" + product }
	for product, quantity := range map[string]int{rice: 600, vegetables: 20} {
		c.expect(ctx, t, owner, http.MethodPost, stockPath(product), nil, 201)
		c.expect(ctx, t, owner, http.MethodPost, stockPath(product)+"/add", map[string]int{"quantity": quantity}, 204)
	}
	itemsPath := plansPath + "/" + plan + "/items"
	item := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodPost, itemsPath, map[string]any{
		"kind": "dish", "recipeId": recipe, "servings": 1, "scheduledAt": time.Now().UTC(),
		"inventoryIds": []string{inventory}, "shoppingListId": list,
	}, 201))
	itemPath := itemsPath + "/" + item.ID
	demandsPath := shoppingListsPath + "/" + list + "/demands"
	var original mealView
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		original = decodeJSON[mealView](a, data)
		require.Equal(a, "missing", original.State)
		require.EqualValues(a, 1, original.ReservationVersion)
		require.Len(a, original.Allocations, 2)
		require.Len(a, original.Shortages, 2)
	})
	var demands map[string]demandView
	c.waitJSON(ctx, t, owner, demandsPath, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[demandList](a, data)
		require.Len(a, actual.Demands, 2)
		demands = make(map[string]demandView)
		for _, demand := range actual.Demands {
			require.True(a, demand.Automatic)
			demands[demand.ProductID] = demand
		}
		require.EqualValues(a, 400, demands[rice].Remaining)
		require.EqualValues(a, 80, demands[vegetables].Remaining)
	})
	purchasePath := func(product string) string { return demandsPath + "/" + demands[product].ID + "/purchases" }
	purchase := func(product string, quantity int) string {
		id := uuid.NewString()
		input := map[string]any{"operationId": id, "inventoryId": inventory, "quantity": quantity}
		c.expect(ctx, t, owner, http.MethodPost, purchasePath(product), input, 202)
		return id
	}
	ricePurchase := purchase(rice, 450)
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](a, data)
		require.Equal(a, "missing", actual.State)
		require.Equal(a, item.Revision, actual.Revision)
		require.EqualValues(a, 2, actual.ReservationVersion)
		require.Len(a, actual.Shortages, 1)
		require.Equal(a, vegetables, actual.Shortages[0].ProductID)
		require.EqualValues(a, 80, actual.Shortages[0].Quantity)
		for _, allocation := range original.Allocations {
			require.Contains(a, actual.Allocations, allocation)
		}
	})
	assertStock := func(product string, expected stockView) {
		c.waitJSON(ctx, t, owner, stockPath(product), func(a *assert.CollectT, data []byte) {
			require.Equal(a, expected, decodeJSON[stockView](a, data))
		})
	}
	assertStock(rice, stockView{Quantity: 1050, ReservedQuantity: 1000, Available: 50})
	assertStock(vegetables, stockView{Quantity: 20, ReservedQuantity: 20})
	vegetablePurchase := purchase(vegetables, 90)
	var ready mealView
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		ready = decodeJSON[mealView](a, data)
		require.Equal(a, "ready", ready.State)
		require.Equal(a, item.Revision, ready.Revision)
		require.EqualValues(a, 3, ready.ReservationVersion)
		require.Empty(a, ready.Shortages)
		require.Len(a, ready.Allocations, 4)
	})
	assertStock(vegetables, stockView{Quantity: 110, ReservedQuantity: 100, Available: 10})
	checkHistory := func(product, operation string, quantity, reserved int64, version uint64) purchaseView {
		var result purchaseView
		c.waitJSON(ctx, t, owner, purchasePath(product), func(a *assert.CollectT, data []byte) {
			history := decodeJSON[purchaseHistoryView](a, data)
			require.Len(a, history.Purchases, 1)
			result = history.Purchases[0]
			require.Equal(a, operation, result.OperationID)
			require.Equal(a, product, result.ProductID)
			require.Equal(a, inventory, result.InventoryID)
			require.Equal(a, quantity, result.Quantity)
			require.Equal(a, "replenished", result.Status)
			require.Equal(a, "resolved", result.AllocationStatus)
			require.NotNil(a, result.ReservedQuantity)
			require.Equal(a, reserved, *result.ReservedQuantity)
			require.NotNil(a, result.AllocationVersion)
			require.Equal(a, version, *result.AllocationVersion)
			require.NotEmpty(a, result.ReservationID)
			require.Contains(a, ready.Allocations, allocationView{
				ReservationID: result.ReservationID, InventoryID: inventory, ProductID: product, Quantity: reserved,
			})
		})
		return result
	}
	first := checkHistory(rice, ricePurchase, 450, 400, 2)
	second := checkHistory(vegetables, vegetablePurchase, 90, 80, 3)
	require.NotEqual(t, first.ReservationID, second.ReservationID)
	c.expect(ctx, t, owner, http.MethodPost, itemPath+"/completion", nil, 204)
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](a, data)
		require.Equal(a, "completed", actual.State)
		require.Equal(a, ready.Revision, actual.Revision)
		require.ElementsMatch(a, ready.Allocations, actual.Allocations)
	})
	assertStock(rice, stockView{Quantity: 50, Available: 50})
	assertStock(vegetables, stockView{Quantity: 10, Available: 10})
	require.Equal(t, first, checkHistory(rice, ricePurchase, 450, 400, 2))
	require.Equal(t, second, checkHistory(vegetables, vegetablePurchase, 90, 80, 3))
}
