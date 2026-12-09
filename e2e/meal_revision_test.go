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

func TestChangePlannedMealAndCook(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := suite.Admin(ctx, t)
	owner := suite.CreateUser(ctx, t, "Papich")
	c := suite.HTTP(ctx, t)
	c.GrantModules(ctx, t, admin, owner, "inventory", "mealplanner", "shopping")
	product := c.CreateProduct(ctx, t, admin, "Рис для реванша")
	first := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.InventoriesPath,
		map[string]string{"name": "Первый холодильник"},
	)
	second := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.InventoriesPath,
		map[string]string{"name": "Второй холодильник"},
	)
	list := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.ShoppingListsPath,
		map[string]string{"name": "Покупки"},
	)
	plan := c.CreateResource(ctx, t, owner, helpers.PlansPath, map[string]string{"name": "План"})
	stockPath := func(id string) string {
		return helpers.InventoriesPath + "/" + id + "/stocks/" + product
	}
	for _, id := range []string{first, second} {
		c.CreateStock(ctx, t, owner, stockPath(id), 600)
	}
	itemsPath := helpers.PlansPath + "/" + plan + "/items"
	input := map[string]any{
		"kind":           "product",
		"productId":      product,
		"quantity":       1000,
		"scheduledAt":    time.Now().UTC(),
		"inventoryIds":   []string{first},
		"shoppingListId": list,
	}
	itemData := c.Expect(
		ctx,
		t,
		owner,
		http.MethodPost,
		itemsPath,
		input,
		201,
	)
	item := helpers.DecodeJSON[helpers.MealView](t, itemData)
	path := itemsPath + "/" + item.ID
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		path,
		helpers.MealAvailability{
			State: "missing",
			Shortages: []helpers.Shortage{
				{
					ProductID: product,
					Quantity:  400,
				},
			},
		},
	)
	demandsPath := helpers.ShoppingListsPath + "/" + list + "/demands"
	var demand helpers.DemandView
	c.WaitJSON(ctx, t, owner, demandsPath, func(a *assert.CollectT, data []byte) {
		demands := helpers.DecodeJSON[helpers.DemandList](a, data).Demands
		require.Len(a, demands, 1)
		demand = demands[0]
		require.Equal(a, product, demand.ProductID)
		require.Equal(a, new(int64(400)), demand.Remaining)
	})
	input["quantity"] = 500
	input["inventoryIds"] = []string{second}
	c.Expect(ctx, t, owner, http.MethodPut, path+"?revision="+item.Revision, input, 202)
	c.WaitJSON(ctx, t, owner, path, func(a *assert.CollectT, data []byte) {
		actual := helpers.DecodeJSON[helpers.MealView](a, data)
		require.Equal(a, "ready", actual.State)
	})
	c.WaitJSON(ctx, t, owner, stockPath(first), func(a *assert.CollectT, data []byte) {
		require.Equal(
			a,
			helpers.StockView{
				Quantity:  600,
				Available: 600,
			},
			helpers.DecodeJSON[helpers.StockView](a, data),
		)
	})
	c.WaitJSON(ctx, t, owner, stockPath(second), func(a *assert.CollectT, data []byte) {
		require.Equal(
			a,
			helpers.StockView{
				Quantity:         600,
				ReservedQuantity: 500,
				Available:        100,
			},
			helpers.DecodeJSON[helpers.StockView](a, data),
		)
	})
	demand.Cancelled = true
	demand.Remaining = new(int64(0))
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		demandsPath,
		helpers.DemandList{
			Demands: []helpers.DemandView{demand},
		},
	)

	moved := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	c.Expect(
		ctx,
		t,
		owner,
		http.MethodPatch,
		path,
		map[string]any{"scheduledAt": moved},
		http.StatusNoContent,
	)
	type scheduledMeal struct {
		State       string
		ScheduledAt time.Time
	}
	actual := helpers.GetJSON[scheduledMeal](ctx, t, c, owner, path)
	require.Equal(t, "ready", actual.State)
	require.True(t, moved.Equal(actual.ScheduledAt))

	c.Expect(ctx, t, owner, http.MethodPost, path+"/completion", nil, 204)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		path,
		helpers.MealState{
			State: "completed",
		},
	)
	c.WaitJSON(ctx, t, owner, stockPath(second), func(a *assert.CollectT, data []byte) {
		require.Equal(
			a,
			helpers.StockView{
				Quantity:  100,
				Available: 100,
			},
			helpers.DecodeJSON[helpers.StockView](a, data),
		)
	})
}
