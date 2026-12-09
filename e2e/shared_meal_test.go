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

func TestSharedMealPurchaseAndCooking(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := suite.Admin(ctx, t)
	owner := suite.CreateUser(ctx, t, "Cook")
	member := suite.CreateUser(ctx, t, "Partner")
	c := suite.HTTP(ctx, t)
	for _, user := range []helpers.User{owner, member} {
		c.GrantModules(ctx, t, admin, user, "inventory", "recipes", "mealplanner", "shopping")
	}

	product := c.CreateProduct(ctx, t, admin, "Rice")
	inventory := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.InventoriesPath,
		map[string]string{"name": "Shared fridge"},
	)
	list := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.ShoppingListsPath,
		map[string]string{"name": "Groceries"},
	)
	plan := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.PlansPath,
		map[string]string{"name": "Meal plan"},
	)
	recipe := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.RecipesPath,
		map[string]any{
			"name":         "Rice",
			"description":  "",
			"instructions": "Сварить рис",
			"servings":     1,
			"ingredients": []map[string]any{
				{
					"productId": product,
					"quantity":  1000,
				},
			},
		},
	)
	inventoryPath := helpers.InventoriesPath + "/" + inventory
	stockPath := inventoryPath + "/stocks/" + product
	planPath := helpers.PlansPath + "/" + plan
	listPath := helpers.ShoppingListsPath + "/" + list
	c.Share(ctx, t, owner, member, "inventory", inventory, "editor")
	c.Share(ctx, t, owner, member, "shopping_list", list, "editor")
	c.Share(ctx, t, owner, member, "meal_plan", plan, "editor")
	c.CreateStock(ctx, t, owner, stockPath, 600)

	itemData := c.Expect(
		ctx,
		t,
		owner,
		http.MethodPost,
		planPath+"/items",
		map[string]any{
			"kind":           "dish",
			"recipeId":       recipe,
			"servings":       1,
			"scheduledAt":    time.Now().Add(time.Hour).UTC(),
			"inventoryIds":   []string{inventory},
			"shoppingListId": list,
		},
		http.StatusCreated,
	)
	item := helpers.DecodeJSON[helpers.Identifier](t, itemData)
	itemPath := planPath + "/items/" + item.ID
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
					ProductID: product,
					Quantity:  400,
				},
			},
		},
	)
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

	demandsPath := listPath + "/demands"
	var demand helpers.DemandView
	c.WaitJSON(ctx, t, member, demandsPath, func(a *assert.CollectT, data []byte) {
		demands := helpers.DecodeJSON[helpers.DemandList](a, data).Demands
		require.Len(a, demands, 1)
		demand = demands[0]
		require.Equal(
			a,
			helpers.DemandView{
				ID:        demand.ID,
				ProductID: product,
				Automatic: true,
				Required:  400,
				Remaining: new(int64(400)),
			},
			demand,
		)
		require.NotEmpty(a, demand.ID)
	})
	purchasePath := demandsPath + "/" + demand.ID + "/purchases"
	first := uuid.NewString()
	c.Expect(
		ctx,
		t,
		member,
		http.MethodPost,
		purchasePath,
		map[string]any{
			"operationId": first,
			"inventoryId": inventory,
			"quantity":    250,
		},
		http.StatusAccepted,
	)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		member,
		stockPath,
		helpers.StockView{
			Quantity:         850,
			ReservedQuantity: 850,
		},
	)
	c.WaitJSON(ctx, t, member, demandsPath, func(a *assert.CollectT, data []byte) {
		demands := helpers.DecodeJSON[helpers.DemandList](a, data).Demands
		require.Len(a, demands, 1)
		require.Equal(a, demand.ID, demands[0].ID)
		require.EqualValues(a, 250, demands[0].Purchased)
		require.Equal(a, new(int64(150)), demands[0].Remaining)
		require.Zero(a, demands[0].Pending)
	})

	second := uuid.NewString()
	c.Expect(
		ctx,
		t,
		member,
		http.MethodPost,
		purchasePath,
		map[string]any{
			"operationId": second,
			"inventoryId": inventory,
			"quantity":    200,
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
		member,
		stockPath,
		helpers.StockView{
			Quantity:         1050,
			ReservedQuantity: 1000,
			Available:        50,
		},
	)
	c.WaitJSON(ctx, t, member, demandsPath, func(a *assert.CollectT, data []byte) {
		demands := helpers.DecodeJSON[helpers.DemandList](a, data).Demands
		require.Len(a, demands, 1)
		require.EqualValues(a, 450, demands[0].Purchased)
		require.Equal(a, new(int64(0)), demands[0].Remaining)
		require.Zero(a, demands[0].Pending)
	})
	c.WaitJSON(ctx, t, member, purchasePath, func(a *assert.CollectT, data []byte) {
		purchases := helpers.DecodeJSON[helpers.PurchaseHistoryView](a, data).Purchases
		require.Len(a, purchases, 2)
		quantities := map[string]int64{}
		for _, purchase := range purchases {
			require.Equal(a, "replenished", purchase.Status)
			quantities[purchase.OperationID] = purchase.Quantity
		}
		require.Equal(
			a,
			map[string]int64{
				first:  250,
				second: 200,
			},
			quantities,
		)
	})

	c.Expect(ctx, t, member, http.MethodPost, itemPath+"/completion", nil, http.StatusNoContent)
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
		stockPath,
		helpers.StockView{
			Quantity:  50,
			Available: 50,
		},
	)
}
