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

	"e2e/internal/helpers"
)

func TestMealMultipleProductShortages(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := suite.Admin(ctx, t)
	owner := suite.CreateUser(ctx, t, "Cook")
	c := suite.HTTP(ctx, t)
	c.GrantModules(ctx, t, admin, owner, "inventory", "recipes", "mealplanner", "shopping")
	rice := c.CreateProduct(ctx, t, admin, "Rice")
	vegetables := c.CreateProduct(ctx, t, admin, "Vegetables")
	inventory := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.InventoriesPath,
		map[string]string{"name": "Stock"},
	)
	list := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.ShoppingListsPath,
		map[string]string{"name": "Shopping"},
	)
	plan := c.CreateResource(ctx, t, owner, helpers.PlansPath, map[string]string{"name": "Plan"})
	recipe := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.RecipesPath,
		map[string]any{
			"name":         "Rice and vegetables",
			"description":  "",
			"instructions": "Cook",
			"servings":     1,
			"ingredients": []map[string]any{
				{
					"productId": rice,
					"quantity":  1000,
				},
				{
					"productId": vegetables,
					"quantity":  100,
				},
			},
		},
	)
	stockPath := func(product string) string {
		return helpers.InventoriesPath + "/" + inventory + "/stocks/" + product
	}
	for product, quantity := range map[string]int{
		rice:       600,
		vegetables: 20,
	} {
		c.CreateStock(ctx, t, owner, stockPath(product), quantity)
	}
	itemsPath := helpers.PlansPath + "/" + plan + "/items"
	itemData := c.Expect(
		ctx,
		t,
		owner,
		http.MethodPost,
		itemsPath,
		map[string]any{
			"kind":           "dish",
			"recipeId":       recipe,
			"servings":       1,
			"scheduledAt":    time.Now().UTC(),
			"inventoryIds":   []string{inventory},
			"shoppingListId": list,
		},
		201,
	)
	item := helpers.DecodeJSON[helpers.MealView](t, itemData)
	itemPath := itemsPath + "/" + item.ID
	demandsPath := helpers.ShoppingListsPath + "/" + list + "/demands"
	c.WaitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		actual := helpers.DecodeJSON[helpers.MealAvailability](a, data)
		require.Equal(a, "missing", actual.State)
		require.ElementsMatch(
			a,
			[]helpers.Shortage{
				{
					ProductID: rice,
					Quantity:  400,
				},
				{
					ProductID: vegetables,
					Quantity:  80,
				},
			},
			actual.Shortages,
		)
	})

	var demands map[string]helpers.DemandView
	c.WaitJSON(ctx, t, owner, demandsPath, func(a *assert.CollectT, data []byte) {
		actual := helpers.DecodeJSON[helpers.DemandList](a, data)
		require.Len(a, actual.Demands, 2)
		demands = make(map[string]helpers.DemandView)
		for _, demand := range actual.Demands {
			require.True(a, demand.Automatic)
			demands[demand.ProductID] = demand
		}
		require.Equal(a, new(int64(400)), demands[rice].Remaining)
		require.Equal(a, new(int64(80)), demands[vegetables].Remaining)
	})
	purchasePath := func(product string) string {
		return demandsPath + "/" + demands[product].ID + "/purchases"
	}
	c.Expect(
		ctx,
		t,
		owner,
		http.MethodPost,
		purchasePath(rice),
		map[string]any{
			"operationId": uuid.NewString(),
			"inventoryId": inventory,
			"quantity":    450,
		},
		http.StatusAccepted,
	)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		itemPath,
		helpers.MealAvailability{
			State: "missing",
			Shortages: []helpers.Shortage{
				{
					ProductID: vegetables,
					Quantity:  80,
				},
			},
		},
	)

	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		stockPath(rice),
		helpers.StockView{
			Quantity:         1050,
			ReservedQuantity: 1000,
			Available:        50,
		},
	)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		stockPath(vegetables),
		helpers.StockView{
			Quantity:         20,
			ReservedQuantity: 20,
		},
	)
	c.Expect(
		ctx,
		t,
		owner,
		http.MethodPost,
		purchasePath(vegetables),
		map[string]any{
			"operationId": uuid.NewString(),
			"inventoryId": inventory,
			"quantity":    90,
		},
		http.StatusAccepted,
	)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		itemPath,
		helpers.MealState{
			State: "ready",
		},
	)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		stockPath(vegetables),
		helpers.StockView{
			Quantity:         110,
			ReservedQuantity: 100,
			Available:        10,
		},
	)

	c.Expect(ctx, t, owner, http.MethodPost, itemPath+"/completion", nil, http.StatusNoContent)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		itemPath,
		helpers.MealState{
			State: "completed",
		},
	)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		stockPath(rice),
		helpers.StockView{
			Quantity:  50,
			Available: 50,
		},
	)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		owner,
		stockPath(vegetables),
		helpers.StockView{
			Quantity:  10,
			Available: 10,
		},
	)
}
