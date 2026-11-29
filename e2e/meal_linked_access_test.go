//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMealLinkedResourceAccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Owner")
	member := createSystemUser(ctx, t, "Editor")
	c := newSystemHTTP(ctx, t)
	for _, user := range []systemUser{owner, member} {
		c.grantModules(ctx, t, admin, user, "inventory", "recipes", "mealplanner", "shopping", "access")
	}
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Rice " + uuid.NewString(), "unit": "g"}, 201)).ID
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Stock"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Purchases"})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "Plan"})
	recipe := c.createResource(ctx, t, owner, recipesPath, map[string]any{
		"name": "Rice", "description": "", "instructions": "Cook", "servings": 1,
		"ingredients": []map[string]any{{"productId": product, "quantity": 200}},
	})
	c.share(ctx, t, owner, member, "meal_plan", plan, "editor")
	c.share(ctx, t, owner, member, "inventory", inventory, "viewer")
	c.share(ctx, t, owner, member, "shopping_list", list, "viewer")
	stockPath := inventoriesPath + "/" + inventory + "/stocks/" + product
	c.expect(ctx, t, owner, http.MethodPost, stockPath, nil, 201)
	c.expect(ctx, t, owner, http.MethodPost, stockPath+"/add", map[string]int{"quantity": 600}, 204)
	itemsPath := plansPath + "/" + plan + "/items"
	demandsPath := shoppingListsPath + "/" + list + "/demands"
	when := time.Now().UTC()
	input := map[string]any{
		"kind": "dish", "recipeId": recipe, "servings": 1, "scheduledAt": when,
		"inventoryIds": []string{inventory}, "shoppingListId": list,
	}

	// Editing a plan does not authorize mutations of its linked resources.
	c.expect(ctx, t, member, http.MethodPost, itemsPath, input, 403)
	inventoryGrant := accessPath + "/inventory/" + inventory + "/members/" + member.id
	c.expect(ctx, t, owner, http.MethodPut, inventoryGrant, map[string]string{"role": "editor"}, 204)
	c.expect(ctx, t, member, http.MethodPost, itemsPath, input, 403)
	listGrant := accessPath + "/shopping_list/" + list + "/members/" + member.id
	c.expect(ctx, t, owner, http.MethodPut, listGrant, map[string]string{"role": "editor"}, 204)
	c.expect(ctx, t, member, http.MethodPost, itemsPath, input, 403)
	input["recipeId"] = uuid.NewString()
	c.expect(ctx, t, member, http.MethodPost, itemsPath, input, 403)
	input["recipeId"] = recipe
	c.expect(ctx, t, member, http.MethodPost, itemsPath, map[string]any{
		"kind": "product", "productId": uuid.NewString(), "quantity": 200, "scheduledAt": when,
		"inventoryIds": []string{inventory}, "shoppingListId": list,
	}, 400)
	interval := url.Values{
		"from": {when.Add(-time.Hour).Format(time.RFC3339Nano)},
		"to":   {when.Add(time.Hour).Format(time.RFC3339Nano)},
	}
	calendar := decodeJSON[struct{ Items []mealView }](t,
		c.expect(ctx, t, owner, http.MethodGet, itemsPath+"?"+interval.Encode(), nil, 200))
	require.Empty(t, calendar.Items)
	require.Equal(t, stockView{Quantity: 600, Available: 600},
		decodeJSON[stockView](t, c.expect(ctx, t, owner, http.MethodGet, stockPath, nil, 200)))

	// A recipe needs only Viewer; Inventory and ShoppingList need Editor.
	c.share(ctx, t, owner, member, "recipe", recipe, "viewer")
	item := decodeJSON[mealView](t, c.expect(ctx, t, member, http.MethodPost, itemsPath, input, 201))
	itemPath := itemsPath + "/" + item.ID
	var ready mealView
	c.waitJSON(ctx, t, owner, itemPath, func(a *assert.CollectT, data []byte) {
		ready = decodeJSON[mealView](a, data)
		require.Equal(a, "ready", ready.State)
		require.Equal(a, item.Revision, ready.Revision)
		require.Len(a, ready.Allocations, 1)
		require.EqualValues(a, 200, ready.Allocations[0].Quantity)
	})
	input["servings"] = 2
	revisionPath := itemPath + "?revision=" + ready.Revision
	c.expect(ctx, t, owner, http.MethodPut, inventoryGrant, map[string]string{"role": "viewer"}, 204)
	c.expect(ctx, t, member, http.MethodPut, revisionPath, input, 403)
	c.expect(ctx, t, owner, http.MethodPut, inventoryGrant, map[string]string{"role": "editor"}, 204)
	c.expect(ctx, t, owner, http.MethodPut, listGrant, map[string]string{"role": "viewer"}, 204)
	c.expect(ctx, t, member, http.MethodPut, revisionPath, input, 403)
	c.expect(ctx, t, owner, http.MethodPut, listGrant, map[string]string{"role": "editor"}, 204)
	c.expect(ctx, t, owner, http.MethodDelete, accessPath+"/recipe/"+recipe+"/members/"+member.id, nil, 204)
	c.expect(ctx, t, member, http.MethodPut, revisionPath, input, 403)

	// Rejected replacements leave the active revision and its allocation intact.
	require.Equal(t, ready, decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodGet, itemPath, nil, 200)))
	require.Equal(t, stockView{Quantity: 600, ReservedQuantity: 200, Available: 400},
		decodeJSON[stockView](t, c.expect(ctx, t, owner, http.MethodGet, stockPath, nil, 200)))
	require.Empty(t, decodeJSON[demandList](t, c.expect(ctx, t, owner, http.MethodGet, demandsPath, nil, 200)).Demands)
}
