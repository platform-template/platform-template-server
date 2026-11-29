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

func TestIndependentMealsCompeteForStock(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Cook")
	c := newSystemHTTP(ctx, t)
	c.grantModules(ctx, t, admin, owner, "inventory", "mealplanner", "shopping")
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Contended stock " + uuid.NewString(), "unit": "g"}, 201)).ID
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Shared stock"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Shopping"})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "Plan"})
	stockPath := inventoriesPath + "/" + inventory + "/stocks/" + product
	c.expect(ctx, t, owner, http.MethodPost, stockPath, nil, 201)
	c.expect(ctx, t, owner, http.MethodPost, stockPath+"/add", map[string]int{"quantity": 600}, 204)
	itemsPath := plansPath + "/" + plan + "/items"
	input := map[string]any{
		"kind": "product", "productId": product, "quantity": 400,
		"scheduledAt": time.Now().UTC(), "inventoryIds": []string{inventory}, "shoppingListId": list,
	}
	type response struct {
		code int
		data []byte
		err  error
	}
	start := make(chan struct{})
	responses := make(chan response, 2)
	for range 2 {
		go func() {
			<-start
			code, data, err := c.call(ctx, owner, http.MethodPost, itemsPath, input, nil)
			responses <- response{code: code, data: data, err: err}
		}()
	}
	close(start)
	var ready, missing mealView
	for range 2 {
		result := <-responses
		require.NoError(t, result.err)
		require.Equal(t, 201, result.code, "%s", result.data)
		created := decodeJSON[mealView](t, result.data)
		c.waitJSON(ctx, t, owner, itemsPath+"/"+created.ID, func(a *assert.CollectT, data []byte) {
			actual := decodeJSON[mealView](a, data)
			require.Contains(a, []string{"ready", "missing"}, actual.State)
			require.Equal(a, created.Revision, actual.Revision)
			require.EqualValues(a, 1, actual.ReservationVersion)
			require.Len(a, actual.Allocations, 1)
			require.Equal(a, inventory, actual.Allocations[0].InventoryID)
			require.Equal(a, product, actual.Allocations[0].ProductID)
			if actual.State == "ready" {
				require.EqualValues(a, 400, actual.Allocations[0].Quantity)
				require.Empty(a, actual.Shortages)
				ready = actual
			} else {
				require.EqualValues(a, 200, actual.Allocations[0].Quantity)
				require.Len(a, actual.Shortages, 1)
				require.Equal(a, product, actual.Shortages[0].ProductID)
				require.EqualValues(a, 200, actual.Shortages[0].Quantity)
				missing = actual
			}
		})
	}
	require.NotEmpty(t, ready.ID)
	require.NotEmpty(t, missing.ID)
	require.NotEqual(t, ready.ID, missing.ID)
	require.NotEqual(t, ready.Allocations[0].ReservationID, missing.Allocations[0].ReservationID)
	assertStock := func(expected stockView) {
		c.waitJSON(ctx, t, owner, stockPath, func(a *assert.CollectT, data []byte) {
			require.Equal(a, expected, decodeJSON[stockView](a, data))
		})
	}
	assertStock(stockView{Quantity: 600, ReservedQuantity: 600})
	c.expect(ctx, t, owner, http.MethodPost, itemsPath+"/"+missing.ID+"/completion", nil, 400)
	c.expect(ctx, t, owner, http.MethodPost, itemsPath+"/"+missing.ID+"/cancellation", nil, 204)
	c.waitJSON(ctx, t, owner, itemsPath+"/"+missing.ID, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](a, data)
		require.Equal(a, "cancelled", actual.State)
		require.Equal(a, missing.Revision, actual.Revision)
	})
	assertStock(stockView{Quantity: 600, ReservedQuantity: 400, Available: 200})
	require.Equal(t, ready, decodeJSON[mealView](t,
		c.expect(ctx, t, owner, http.MethodGet, itemsPath+"/"+ready.ID, nil, 200)))
	c.expect(ctx, t, owner, http.MethodPost, itemsPath+"/"+ready.ID+"/completion", nil, 204)
	c.waitJSON(ctx, t, owner, itemsPath+"/"+ready.ID, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](a, data)
		require.Equal(a, "completed", actual.State)
		require.Equal(a, ready.Revision, actual.Revision)
		require.ElementsMatch(a, ready.Allocations, actual.Allocations)
	})
	assertStock(stockView{Quantity: 200, Available: 200})
}
