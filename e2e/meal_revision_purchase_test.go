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

func TestLatePurchaseDoesNotRestoreReplacedMealRevision(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Cook")
	c := newSystemHTTP(ctx, t)
	c.grantModules(ctx, t, admin, owner, "inventory", "mealplanner", "shopping")
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Replacement rice " + uuid.NewString(), "unit": "g"}, 201)).ID
	first := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Original stock"})
	second := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Replacement stock"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Shopping"})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "Plan"})
	stockPath := func(id string) string { return inventoriesPath + "/" + id + "/stocks/" + product }
	for _, id := range []string{first, second} {
		c.expect(ctx, t, owner, http.MethodPost, stockPath(id), nil, 201)
		c.expect(ctx, t, owner, http.MethodPost, stockPath(id)+"/add", map[string]int{"quantity": 600}, 204)
	}
	itemsPath := plansPath + "/" + plan + "/items"
	input := map[string]any{
		"kind": "product", "productId": product, "quantity": 1000,
		"scheduledAt": time.Now().UTC(), "inventoryIds": []string{first}, "shoppingListId": list,
	}
	item := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodPost, itemsPath, input, 201))
	itemPath := itemsPath + "/" + item.ID
	demandsPath := shoppingListsPath + "/" + list + "/demands"
	var original mealView
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		original = decodeJSON[mealView](a, data)
		require.Equal(a, "missing", original.State)
		require.Len(a, original.Allocations, 1)
		require.EqualValues(a, 600, original.Allocations[0].Quantity)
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
	purchase := map[string]any{"operationId": operation, "inventoryId": first, "quantity": 250}
	const consumer = "inventory-message-handler"
	require.NoError(t, env.StopService(ctx, consumer))
	t.Cleanup(func() {
		cleanupCtx, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		_ = env.StartService(cleanupCtx, consumer)
	})
	c.expect(ctx, t, owner, http.MethodPost, purchasePath, purchase, 202)
	input["quantity"] = 500
	input["inventoryIds"] = []string{second}
	c.expect(ctx, t, owner, http.MethodPut, itemPath+"?revision="+item.Revision, input, 202)
	c.waitJSON(ctx, t, owner, demandsPath, func(a *assert.CollectT, data []byte) {
		demands := decodeJSON[demandList](a, data).Demands
		require.Len(a, demands, 1)
		require.True(a, demands[0].Cancelled)
		require.EqualValues(a, 250, demands[0].Pending)
	})
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](a, data)
		require.Equal(a, "cancelling", actual.State)
		require.Equal(a, original.Revision, actual.Revision)
	})
	require.NoError(t, env.StartService(ctx, consumer))

	var replacement mealView
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		replacement = decodeJSON[mealView](a, data)
		require.Equal(a, "ready", replacement.State)
		require.NotEqual(a, original.Revision, replacement.Revision)
		require.EqualValues(a, 1, replacement.ReservationVersion)
		require.Len(a, replacement.Allocations, 1)
		require.Equal(a, second, replacement.Allocations[0].InventoryID)
		require.EqualValues(a, 500, replacement.Allocations[0].Quantity)
		require.NotEqual(a, original.Allocations[0].ReservationID, replacement.Allocations[0].ReservationID)
	})
	// The first purchase may have been allocated just before cancellation.
	// Regardless of event order, no old reservation may remain active.
	c.waitJSON(ctx, t, owner, stockPath(first), func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: 850, Available: 850}, decodeJSON[stockView](a, data))
	})
	c.waitJSON(ctx, t, owner, stockPath(second), func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: 600, ReservedQuantity: 500, Available: 100},
			decodeJSON[stockView](a, data))
	})
	var history purchaseHistoryView
	c.waitJSON(ctx, t, owner, purchasePath, func(a *assert.CollectT, data []byte) {
		history = decodeJSON[purchaseHistoryView](a, data)
		require.Len(a, history.Purchases, 1)
		require.Equal(a, operation, history.Purchases[0].OperationID)
		require.Equal(a, "replenished", history.Purchases[0].Status)
		require.Equal(a, "resolved", history.Purchases[0].AllocationStatus)
	})
	c.expect(ctx, t, owner, http.MethodPost, purchasePath, purchase, 202)

	// A purchase registered against the historical demand after replacement
	// is physical stock only and cannot allocate to either meal revision.
	lateOperation := uuid.NewString()
	c.expect(ctx, t, owner, http.MethodPost, purchasePath,
		map[string]any{"operationId": lateOperation, "inventoryId": first, "quantity": 200}, 202)
	c.waitJSON(ctx, t, owner, purchasePath, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[purchaseHistoryView](a, data)
		require.Len(a, actual.Purchases, 2)
		require.Contains(a, actual.Purchases, history.Purchases[0])
		for _, candidate := range actual.Purchases {
			if candidate.OperationID == lateOperation {
				require.Equal(a, "replenished", candidate.Status)
				require.Equal(a, "resolved", candidate.AllocationStatus)
				require.NotNil(a, candidate.ReservedQuantity)
				require.Zero(a, *candidate.ReservedQuantity)
				require.Empty(a, candidate.ReservationID)
				return
			}
		}
		require.Fail(a, "late purchase missing")
	})
	c.waitJSON(ctx, t, owner, stockPath(first), func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: 1050, Available: 1050}, decodeJSON[stockView](a, data))
	})
	require.Equal(t, replacement, decodeJSON[mealView](t,
		c.expect(ctx, t, owner, http.MethodGet, itemPath, nil, 200)))
	require.Equal(t, stockView{Quantity: 600, ReservedQuantity: 500, Available: 100},
		decodeJSON[stockView](t, c.expect(ctx, t, owner, http.MethodGet, stockPath(second), nil, 200)))
	c.expect(ctx, t, owner, http.MethodPut, itemPath+"?revision="+original.Revision, input, 409)
	c.expect(ctx, t, owner, http.MethodPost, itemPath+"/completion", nil, 204)
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](a, data)
		require.Equal(a, "completed", actual.State)
		require.Equal(a, replacement.Revision, actual.Revision)
		require.ElementsMatch(a, replacement.Allocations, actual.Allocations)
	})
	c.waitJSON(ctx, t, owner, stockPath(second), func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: 100, Available: 100}, decodeJSON[stockView](a, data))
	})
	require.Equal(t, stockView{Quantity: 1050, Available: 1050},
		decodeJSON[stockView](t, c.expect(ctx, t, owner, http.MethodGet, stockPath(first), nil, 200)))
}
