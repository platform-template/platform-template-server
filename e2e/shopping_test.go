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

func TestBuyProductsFromManualShoppingList(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	user := suite.CreateUser(ctx, t, "Shopper")
	c.GrantModules(ctx, t, admin, user, "inventory", "shopping")
	product := c.CreateProduct(ctx, t, admin, "Rice")
	inventory := c.CreateResource(
		ctx,
		t,
		user,
		helpers.InventoriesPath,
		map[string]string{"name": "Fridge"},
	)
	list := c.CreateResource(
		ctx,
		t,
		user,
		helpers.ShoppingListsPath,
		map[string]string{"name": "Groceries"},
	)
	demandsPath := helpers.ShoppingListsPath + "/" + list + "/demands"
	stockPath := helpers.InventoriesPath + "/" + inventory + "/stocks/" + product

	demandData := c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		demandsPath,
		map[string]any{
			"productId": product,
			"quantity":  500,
		},
		http.StatusCreated,
	)
	demand := helpers.DecodeJSON[helpers.DemandView](t, demandData)
	require.NotEmpty(t, demand.ID)
	require.Equal(
		t,
		helpers.DemandView{
			ID:        demand.ID,
			ProductID: product,
			Required:  500,
			Remaining: new(int64(500)),
		},
		demand,
	)

	demandPath := demandsPath + "/" + demand.ID
	c.Expect(
		ctx,
		t,
		user,
		http.MethodPatch,
		demandPath,
		map[string]int{"quantity": 700},
		http.StatusNoContent,
	)
	demand.Required = 700
	demand.Remaining = new(int64(700))
	require.Equal(
		t,
		helpers.DemandList{
			Demands: []helpers.DemandView{demand},
		},
		helpers.GetJSON[helpers.DemandList](ctx, t, c, user, demandsPath),
	)

	purchasePath := demandPath + "/purchases"
	first := uuid.NewString()
	purchase := map[string]any{
		"operationId": first,
		"inventoryId": inventory,
		"quantity":    300,
	}
	c.Expect(ctx, t, user, http.MethodPost, purchasePath, purchase, http.StatusAccepted)
	c.Expect(ctx, t, user, http.MethodPost, purchasePath, purchase, http.StatusAccepted)
	demand.Purchased = 300
	demand.Remaining = new(int64(400))
	helpers.WaitEqual(
		ctx,
		t,
		c,
		user,
		demandsPath,
		helpers.DemandList{
			Demands: []helpers.DemandView{demand},
		},
	)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		user,
		stockPath,
		helpers.StockView{
			Quantity:  300,
			Available: 300,
		},
	)

	second := uuid.NewString()
	c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		purchasePath,
		map[string]any{
			"operationId": second,
			"inventoryId": inventory,
			"quantity":    400,
		},
		http.StatusAccepted,
	)
	demand.Purchased = 700
	demand.Remaining = new(int64(0))
	helpers.WaitEqual(
		ctx,
		t,
		c,
		user,
		demandsPath,
		helpers.DemandList{
			Demands: []helpers.DemandView{demand},
		},
	)
	helpers.WaitEqual(
		ctx,
		t,
		c,
		user,
		stockPath,
		helpers.StockView{
			Quantity:  700,
			Available: 700,
		},
	)

	c.WaitJSON(ctx, t, user, purchasePath, func(a *assert.CollectT, data []byte) {
		type purchaseView struct {
			OperationID string
			InventoryID string
			ProductID   string
			Quantity    int64
			Status      string
		}
		history := helpers.DecodeJSON[struct{ Purchases []purchaseView }](a, data)
		require.ElementsMatch(
			a,
			[]purchaseView{
				{
					OperationID: first,
					InventoryID: inventory,
					ProductID:   product,
					Quantity:    300,
					Status:      "replenished",
				},
				{
					OperationID: second,
					InventoryID: inventory,
					ProductID:   product,
					Quantity:    400,
					Status:      "replenished",
				},
			},
			history.Purchases,
		)
	})
}

func TestShareShoppingList(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	owner := suite.CreateUser(ctx, t, "Owner")
	member := suite.CreateUser(ctx, t, "Member")

	c.GrantModules(ctx, t, admin, owner, "shopping")
	c.GrantModules(ctx, t, admin, member, "shopping")
	id := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.ShoppingListsPath,
		map[string]string{"name": "Groceries"},
	)
	update := map[string]string{"name": "Shared groceries"}
	path := helpers.ShoppingListsPath + "/" + id
	membersPath := path + "/members"
	memberPath := membersPath + "/" + member.ID

	c.Expect(ctx, t, member, http.MethodGet, path, nil, http.StatusNotFound)
	c.Expect(ctx, t, admin, http.MethodGet, path, nil, http.StatusNotFound)
	list := helpers.GetJSON[helpers.ShoppingListView](ctx, t, c, member, helpers.ShoppingListsPath)
	require.Equal(t, []helpers.ResourceView{}, list.Lists)

	c.Expect(
		ctx,
		t,
		owner,
		http.MethodPost,
		membersPath,
		map[string]string{
			"userId": member.ID,
			"role":   "viewer",
		},
		http.StatusNoContent,
	)
	c.Expect(ctx, t, member, http.MethodGet, path, nil, http.StatusOK)
	list = helpers.GetJSON[helpers.ShoppingListView](ctx, t, c, member, helpers.ShoppingListsPath)
	require.Equal(t, []helpers.ResourceView{
		{
			ID:   id,
			Name: "Groceries",
			Role: "viewer",
		},
	}, list.Lists)
	c.Expect(ctx, t, member, http.MethodPatch, path, update, http.StatusNotFound)
	require.Equal(
		t,
		"Groceries",
		helpers.GetJSON[helpers.ResourceView](ctx, t, c, owner, path).Name,
	)

	role := map[string]string{"role": "editor"}
	c.Expect(ctx, t, member, http.MethodPut, memberPath, role, http.StatusForbidden)
	c.Expect(ctx, t, owner, http.MethodPut, memberPath, role, http.StatusNoContent)
	c.Expect(ctx, t, member, http.MethodPatch, path, update, http.StatusNoContent)
	require.Equal(
		t,
		"Shared groceries",
		helpers.GetJSON[helpers.ResourceView](ctx, t, c, owner, path).Name,
	)
	list = helpers.GetJSON[helpers.ShoppingListView](ctx, t, c, member, helpers.ShoppingListsPath)
	require.Equal(t, []helpers.ResourceView{
		{
			ID:   id,
			Name: "Shared groceries",
			Role: "editor",
		},
	}, list.Lists)

	c.Expect(ctx, t, owner, http.MethodDelete, memberPath, nil, http.StatusNoContent)
	c.Expect(ctx, t, member, http.MethodGet, path, nil, http.StatusNotFound)
	update["name"] = "Forbidden rename"
	c.Expect(ctx, t, member, http.MethodPatch, path, update, http.StatusNotFound)
	list = helpers.GetJSON[helpers.ShoppingListView](ctx, t, c, member, helpers.ShoppingListsPath)
	require.Equal(t, []helpers.ResourceView{}, list.Lists)
	require.Equal(
		t,
		"Shared groceries",
		helpers.GetJSON[helpers.ResourceView](ctx, t, c, owner, path).Name,
	)
}
