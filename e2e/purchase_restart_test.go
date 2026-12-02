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

func TestMealPurchaseSurvivesServiceRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Cook")
	c := newSystemHTTP(ctx, t)
	c.grantModules(ctx, t, admin, owner, "inventory", "mealplanner", "shopping", "recipes")
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Restart rice " + uuid.NewString(), "unit": "g"}, 201)).ID
	createRecipe := func(name string) {
		t.Helper()
		c.createResource(ctx, t, owner, recipesPath, map[string]any{
			"name": name, "description": "", "instructions": "Cook", "servings": 1,
			"ingredients": []map[string]any{{"productId": product, "quantity": 100}},
		})
	}
	createRecipe("Before restart")
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Stock"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Shopping"})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "Plan"})
	stockPath := inventoriesPath + "/" + inventory + "/stocks/" + product
	c.expect(ctx, t, owner, http.MethodPost, stockPath, nil, 201)
	c.expect(ctx, t, owner, http.MethodPost, stockPath+"/add", map[string]int{"quantity": 600}, 204)
	itemsPath := plansPath + "/" + plan + "/items"
	item := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodPost, itemsPath, map[string]any{
		"kind": "product", "productId": product, "quantity": 1000, "scheduledAt": time.Now().UTC(),
		"inventoryIds": []string{inventory}, "shoppingListId": list,
	}, 201))
	itemPath := itemsPath + "/" + item.ID
	demandsPath := shoppingListsPath + "/" + list + "/demands"
	var initial mealView
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		initial = decodeJSON[mealView](a, data)
		require.Equal(a, "missing", initial.State)
		require.EqualValues(a, 1, initial.ReservationVersion)
		require.Len(a, initial.Allocations, 1)
		require.EqualValues(a, 600, initial.Allocations[0].Quantity)
	})
	var demand demandView
	c.waitJSON(ctx, t, owner, demandsPath, func(a *assert.CollectT, data []byte) {
		demands := decodeJSON[demandList](a, data).Demands
		require.Len(a, demands, 1)
		demand = demands[0]
		require.EqualValues(a, 400, demand.Remaining)
	})
	purchasePath := demandsPath + "/" + demand.ID + "/purchases"
	operation := uuid.NewString()
	purchase := map[string]any{"operationId": operation, "inventoryId": inventory, "quantity": 450}
	consumers := []string{"inventory-message-handler", "mealplanner-message-handler", "shopping-message-handler"}
	services := []string{"inventory-service", "mealplanner-service", "shopping-service"}
	stop := func(name string) {
		t.Helper()
		require.NoError(t, env.StopService(ctx, name))
		t.Cleanup(func() {
			cleanupCtx, done := context.WithTimeout(context.Background(), 30*time.Second)
			defer done()
			_ = env.StartService(cleanupCtx, name)
		})
	}
	for _, name := range consumers {
		stop(name)
	}
	c.expect(ctx, t, owner, http.MethodPost, purchasePath, purchase, 202)
	pending := decodeJSON[purchaseHistoryView](t, c.expect(ctx, t, owner, http.MethodGet, purchasePath, nil, 200))
	require.Len(t, pending.Purchases, 1)
	require.Equal(t, operation, pending.Purchases[0].OperationID)
	require.Equal(t, "pending", pending.Purchases[0].Status)
	require.Equal(t, "awaiting_allocation", pending.Purchases[0].AllocationStatus)
	require.Nil(t, pending.Purchases[0].ReservedQuantity)
	for _, name := range services {
		stop(name)
	}
	for _, name := range services {
		require.NoError(t, env.StartService(ctx, name))
	}
	// Before consumers resume, all three services must restore their original
	// business state, including the accepted but not yet delivered purchase.
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		require.Equal(a, initial, decodeJSON[mealView](a, data))
	})
	c.waitJSON(ctx, t, owner, stockPath, func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: 600, ReservedQuantity: 600}, decodeJSON[stockView](a, data))
	})
	c.waitJSON(ctx, t, owner, purchasePath, func(a *assert.CollectT, data []byte) {
		require.Equal(a, pending, decodeJSON[purchaseHistoryView](a, data))
	})
	createRecipe("After restart")
	c.expect(ctx, t, owner, http.MethodPost, purchasePath, purchase, 202)
	for _, name := range consumers {
		require.NoError(t, env.StartService(ctx, name))
	}
	var ready mealView
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		ready = decodeJSON[mealView](a, data)
		require.Equal(a, "ready", ready.State)
		require.Equal(a, initial.Revision, ready.Revision)
		require.EqualValues(a, 2, ready.ReservationVersion)
		require.Len(a, ready.Allocations, 2)
		require.Contains(a, ready.Allocations, initial.Allocations[0])
		require.Empty(a, ready.Shortages)
	})
	var resolved purchaseHistoryView
	c.waitJSON(ctx, t, owner, purchasePath, func(a *assert.CollectT, data []byte) {
		resolved = decodeJSON[purchaseHistoryView](a, data)
		require.Len(a, resolved.Purchases, 1)
		actual := resolved.Purchases[0]
		require.Equal(a, operation, actual.OperationID)
		require.Equal(a, "replenished", actual.Status)
		require.Equal(a, "resolved", actual.AllocationStatus)
		require.NotNil(a, actual.ReservedQuantity)
		require.EqualValues(a, 400, *actual.ReservedQuantity)
		require.NotNil(a, actual.AllocationVersion)
		require.EqualValues(a, 2, *actual.AllocationVersion)
		require.Contains(a, ready.Allocations, allocationView{
			ReservationID: actual.ReservationID, InventoryID: inventory, ProductID: product, Quantity: 400,
		})
	})
	c.waitJSON(ctx, t, owner, stockPath, func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: 1050, ReservedQuantity: 1000, Available: 50},
			decodeJSON[stockView](a, data))
	})
	c.waitJSON(ctx, t, owner, demandsPath, func(a *assert.CollectT, data []byte) {
		demands := decodeJSON[demandList](a, data).Demands
		require.Len(a, demands, 1)
		require.Equal(a, demand.ID, demands[0].ID)
		require.EqualValues(a, 450, demands[0].Purchased)
		require.Zero(a, demands[0].Pending)
		require.Zero(a, demands[0].Remaining)
	})
	c.expect(ctx, t, owner, http.MethodPost, itemPath+"/completion", nil, 204)
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](a, data)
		require.Equal(a, "completed", actual.State)
		require.Equal(a, ready.Revision, actual.Revision)
		require.ElementsMatch(a, ready.Allocations, actual.Allocations)
	})
	c.waitJSON(ctx, t, owner, stockPath, func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: 50, Available: 50}, decodeJSON[stockView](a, data))
	})
	require.Equal(t, resolved, decodeJSON[purchaseHistoryView](t,
		c.expect(ctx, t, owner, http.MethodGet, purchasePath, nil, 200)))
}
