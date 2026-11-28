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

func TestMealRevisionCompensatesOldReservations(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Papich")
	c := newSystemHTTP(ctx, t)
	c.grantModules(ctx, t, admin, owner, "inventory", "mealplanner", "shopping", "access")
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Рис для реванша " + uuid.NewString(), "unit": "g"}, 201)).ID
	first := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Первый холодильник"})
	second := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Второй холодильник"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Покупки"})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "План"})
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
	path := itemsPath + "/" + item.ID
	c.waitJSON(ctx, t, owner, path, func(a *assert.CollectT, data []byte) {
		require.Equal(a, "missing", decodeJSON[mealView](a, data).State)
	})
	input["quantity"] = 500
	input["inventoryIds"] = []string{second}
	c.expect(ctx, t, owner, http.MethodPut, path+"?revision="+item.Revision, input, 202)
	var revision string
	c.waitJSON(ctx, t, owner, path, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](a, data)
		require.Equal(a, "ready", actual.State)
		require.NotEqual(a, item.Revision, actual.Revision)
		revision = actual.Revision
	})
	c.expect(ctx, t, owner, http.MethodPut, path+"?revision="+item.Revision, input, 409)
	c.waitJSON(ctx, t, owner, stockPath(first), func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: 600, Available: 600}, decodeJSON[stockView](a, data))
	})
	c.waitJSON(ctx, t, owner, stockPath(second), func(a *assert.CollectT, data []byte) {
		require.Equal(
			a,
			stockView{Quantity: 600, ReservedQuantity: 500, Available: 100},
			decodeJSON[stockView](a, data),
		)
	})
	c.expect(ctx, t, owner, http.MethodPatch, path,
		map[string]any{"scheduledAt": time.Now().Add(time.Hour).UTC()}, 204)
	actual := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodGet, path, nil, 200))
	require.Equal(t, revision, actual.Revision)
	require.Equal(t, "ready", actual.State)
	c.expect(ctx, t, owner, http.MethodPost, path+"/completion", nil, 204)
	c.waitJSON(ctx, t, owner, stockPath(second), func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: 100, Available: 100}, decodeJSON[stockView](a, data))
	})
}
