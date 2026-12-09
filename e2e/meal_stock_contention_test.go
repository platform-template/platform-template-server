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

func TestIndependentMealsCompeteForStock(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := suite.Admin(ctx, t)
	owner := suite.CreateUser(ctx, t, "Cook")
	c := suite.HTTP(ctx, t)
	c.GrantModules(ctx, t, admin, owner, "inventory", "mealplanner", "shopping")
	product := c.CreateProduct(ctx, t, admin, "Contended stock")
	inventory := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.InventoriesPath,
		map[string]string{"name": "Shared stock"},
	)
	list := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.ShoppingListsPath,
		map[string]string{"name": "Shopping"},
	)
	plan := c.CreateResource(ctx, t, owner, helpers.PlansPath, map[string]string{"name": "Plan"})
	stockPath := helpers.InventoriesPath + "/" + inventory + "/stocks/" + product
	c.CreateStock(ctx, t, owner, stockPath, 600)
	itemsPath := helpers.PlansPath + "/" + plan + "/items"
	input := map[string]any{
		"kind":           "product",
		"productId":      product,
		"quantity":       400,
		"scheduledAt":    time.Now().UTC(),
		"inventoryIds":   []string{inventory},
		"shoppingListId": list,
	}
	type response struct {
		value helpers.Response
		err   error
	}
	start := make(chan struct{})
	responses := make(chan response, 2)
	for range 2 {
		go func() {
			<-start
			value, err := c.Call(ctx, owner, http.MethodPost, itemsPath, input)
			responses <- response{
				value: value,
				err:   err,
			}
		}()
	}
	close(start)
	var ready, missing helpers.MealView
	for range 2 {
		result := <-responses
		require.NoError(t, result.err)
		require.Equal(t, 201, result.value.StatusCode, "%s", result.value.Body)
		created := helpers.DecodeJSON[helpers.MealView](t, result.value.Body)
		c.WaitJSON(ctx, t, owner, itemsPath+"/"+created.ID, func(a *assert.CollectT, data []byte) {
			actual := helpers.DecodeJSON[helpers.MealView](a, data)
			require.Contains(a, []string{"ready", "missing"}, actual.State)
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
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		stockPath,
		helpers.StockView{
			Quantity:         600,
			ReservedQuantity: 600,
		},
	)
	c.Expect(ctx, t, owner, http.MethodPost, itemsPath+"/"+missing.ID+"/completion", nil, 400)
	c.Expect(ctx, t, owner, http.MethodPost, itemsPath+"/"+missing.ID+"/cancellation", nil, 204)
	c.WaitJSON(ctx, t, owner, itemsPath+"/"+missing.ID, func(a *assert.CollectT, data []byte) {
		actual := helpers.DecodeJSON[helpers.MealView](a, data)
		require.Equal(a, "cancelled", actual.State)
	})
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		stockPath,
		helpers.StockView{
			Quantity:         600,
			ReservedQuantity: 400,
			Available:        200,
		},
	)
	require.Equal(
		t,
		"ready",
		helpers.GetJSON[helpers.MealView](ctx, t, c, owner, itemsPath+"/"+ready.ID).State,
	)
	c.Expect(ctx, t, owner, http.MethodPost, itemsPath+"/"+ready.ID+"/completion", nil, 204)
	c.WaitJSON(ctx, t, owner, itemsPath+"/"+ready.ID, func(a *assert.CollectT, data []byte) {
		actual := helpers.DecodeJSON[helpers.MealView](a, data)
		require.Equal(a, "completed", actual.State)
	})
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		stockPath,
		helpers.StockView{
			Quantity:  200,
			Available: 200,
		},
	)
}
