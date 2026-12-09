//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"e2e/internal/helpers"
)

func TestManageInventory(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	user := suite.CreateUser(ctx, t, "Inventory owner")
	c.GrantModules(ctx, t, admin, user, "inventory")
	product := c.CreateProduct(ctx, t, admin, "Rice")

	createdData := c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		helpers.InventoriesPath,
		map[string]string{"name": "Fridge"},
		http.StatusCreated,
	)
	created := helpers.DecodeJSON[helpers.InventoryView](t, createdData)
	require.NotEmpty(t, created.ID)
	require.Equal(t, "Fridge", created.Name)

	path := helpers.InventoriesPath + "/" + created.ID
	c.Expect(
		ctx,
		t,
		user,
		http.MethodPatch,
		path,
		map[string]string{"name": "Kitchen"},
		http.StatusNoContent,
	)
	require.Equal(
		t,
		helpers.InventoryView{
			ID:   created.ID,
			Name: "Kitchen",
		},
		helpers.GetJSON[helpers.InventoryView](ctx, t, c, user, path),
	)

	stockPath := path + "/stocks/" + product
	c.Expect(ctx, t, user, http.MethodPost, stockPath, nil, http.StatusCreated)
	c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		stockPath+"/add",
		map[string]int{"quantity": 800},
		http.StatusNoContent,
	)
	require.Equal(
		t,
		helpers.StockDetailsView{
			ProductID: product,
			Exists:    true,
			StockView: helpers.StockView{
				Quantity:  800,
				Available: 800,
			},
		},
		helpers.GetJSON[helpers.StockDetailsView](ctx, t, c, user, stockPath),
	)

	c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		stockPath+"/remove",
		map[string]int{"quantity": 300},
		http.StatusNoContent,
	)
	expected := helpers.StockDetailsView{
		ProductID: product,
		Exists:    true,
		StockView: helpers.StockView{
			Quantity:  500,
			Available: 500,
		},
	}
	require.Equal(
		t,
		expected,
		helpers.GetJSON[helpers.StockDetailsView](ctx, t, c, user, stockPath),
	)
	c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		stockPath+"/remove",
		map[string]int{"quantity": 501},
		http.StatusConflict,
	)
	require.Equal(
		t,
		expected,
		helpers.GetJSON[helpers.StockDetailsView](ctx, t, c, user, stockPath),
	)

	stocks := helpers.GetJSON[helpers.StockListView](ctx, t, c, user, path+"/stocks")
	require.Equal(t, []helpers.StockDetailsView{expected}, stocks.Stocks)
}

func TestShareInventory(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	owner := suite.CreateUser(ctx, t, "Owner")
	member := suite.CreateUser(ctx, t, "Member")

	c.GrantModules(ctx, t, admin, owner, "inventory")
	c.GrantModules(ctx, t, admin, member, "inventory")
	id := c.CreateResource(
		ctx,
		t,
		owner,
		helpers.InventoriesPath,
		map[string]string{"name": "Fridge"},
	)
	update := map[string]string{"name": "Shared fridge"}
	path := helpers.InventoriesPath + "/" + id
	membersPath := path + "/members"
	memberPath := membersPath + "/" + member.ID

	c.Expect(ctx, t, member, http.MethodGet, path, nil, http.StatusNotFound)
	c.Expect(ctx, t, admin, http.MethodGet, path, nil, http.StatusNotFound)
	list := helpers.GetJSON[helpers.InventoryListView](ctx, t, c, member, helpers.InventoriesPath)
	require.Equal(t, []helpers.ResourceView{}, list.Inventories)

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
	list = helpers.GetJSON[helpers.InventoryListView](ctx, t, c, member, helpers.InventoriesPath)
	require.Equal(t, []helpers.ResourceView{
		{
			ID:   id,
			Name: "Fridge",
			Role: "viewer",
		},
	}, list.Inventories)
	c.Expect(ctx, t, member, http.MethodPatch, path, update, http.StatusNotFound)
	require.Equal(
		t,
		"Fridge",
		helpers.GetJSON[helpers.InventoryView](ctx, t, c, owner, path).Name,
	)

	role := map[string]string{"role": "editor"}
	c.Expect(ctx, t, member, http.MethodPut, memberPath, role, http.StatusForbidden)
	c.Expect(ctx, t, owner, http.MethodPut, memberPath, role, http.StatusNoContent)
	c.Expect(ctx, t, member, http.MethodPatch, path, update, http.StatusNoContent)
	require.Equal(
		t,
		"Shared fridge",
		helpers.GetJSON[helpers.InventoryView](ctx, t, c, owner, path).Name,
	)
	list = helpers.GetJSON[helpers.InventoryListView](ctx, t, c, member, helpers.InventoriesPath)
	require.Equal(t, []helpers.ResourceView{
		{
			ID:   id,
			Name: "Shared fridge",
			Role: "editor",
		},
	}, list.Inventories)

	c.Expect(ctx, t, owner, http.MethodDelete, memberPath, nil, http.StatusNoContent)
	c.Expect(ctx, t, member, http.MethodGet, path, nil, http.StatusNotFound)
	update["name"] = "Forbidden rename"
	c.Expect(ctx, t, member, http.MethodPatch, path, update, http.StatusNotFound)
	list = helpers.GetJSON[helpers.InventoryListView](ctx, t, c, member, helpers.InventoriesPath)
	require.Equal(t, []helpers.ResourceView{}, list.Inventories)
	require.Equal(
		t,
		"Shared fridge",
		helpers.GetJSON[helpers.InventoryView](ctx, t, c, owner, path).Name,
	)
}
