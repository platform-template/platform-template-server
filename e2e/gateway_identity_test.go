//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestResourceRolesInLists(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Owner")
	member := createSystemUser(ctx, t, "Member")
	c.grantModules(ctx, t, admin, owner, "inventory", "recipes", "mealplanner", "shopping")
	// Business permissions do not require a separate global Access grant.
	c.grantModules(ctx, t, admin, member, "inventory", "recipes", "mealplanner", "shopping")
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Rice " + uuid.NewString(), "unit": "g"}, 201)).ID
	recipeInput := map[string]any{
		"name": "Rice", "description": "", "instructions": "Cook", "servings": 1,
		"ingredients": []map[string]any{{"productId": product, "quantity": 100}},
	}
	for _, tc := range []struct {
		path, resourceType, key string
		input                   any
	}{
		{inventoriesPath, "inventory", "inventories", map[string]string{"name": "Fridge"}},
		{recipesPath, "recipe", "recipes", recipeInput},
		{plansPath, "meal_plan", "plans", map[string]string{"name": "Plan"}},
		{shoppingListsPath, "shopping_list", "lists", map[string]string{"name": "List"}},
	} {
		t.Run(tc.resourceType, func(t *testing.T) {
			id := c.createResource(ctx, t, owner, tc.path, tc.input)
			type resource struct {
				ID   string
				Role string
			}
			get := func(user systemUser) []resource {
				t.Helper()
				return decodeJSON[map[string][]resource](t,
					c.expect(ctx, t, user, http.MethodGet, tc.path, nil, 200))[tc.key]
			}
			require.Equal(t, []resource{{ID: id, Role: "owner"}}, get(owner))
			require.Empty(t, get(member))
			membersPath := tc.path + "/" + id + "/members"
			type memberView struct {
				UserID string
				Role   string
			}
			type memberList struct{ Members []memberView }
			initial := decodeJSON[memberList](t, c.expect(ctx, t, owner, http.MethodGet, membersPath, nil, 200))
			require.Equal(t, []memberView{{UserID: owner.id, Role: "owner"}}, initial.Members)
			c.expect(ctx, t, member, http.MethodGet, membersPath, nil, 403)
			c.expect(ctx, t, admin, http.MethodGet, membersPath, nil, 403)
			c.expect(
				ctx,
				t,
				owner,
				http.MethodPost,
				membersPath,
				map[string]string{"userId": uuid.NewString(), "role": "viewer"},
				400,
			)
			c.expect(ctx, t, owner, http.MethodPut, membersPath+"/"+owner.id, map[string]string{"role": "viewer"}, 403)
			c.expect(ctx, t, owner, http.MethodDelete, membersPath+"/"+owner.id, nil, 403)
			c.share(ctx, t, owner, member, tc.resourceType, id, "viewer")
			require.Equal(t, []resource{{ID: id, Role: "viewer"}}, get(member))
			c.expect(ctx, t, member, http.MethodGet, membersPath, nil, 200)
			c.expect(ctx, t, member, http.MethodPut, membersPath+"/"+member.id, map[string]string{"role": "owner"}, 403)
			memberPath := resourcePath(tc.resourceType) + "/" + id + "/members/" + member.id
			change := map[string]string{"role": "editor"}
			code, _, err := c.call(ctx, owner, http.MethodPut, memberPath, change,
				http.Header{"Origin": {"https://example.org"}})
			require.NoError(t, err)
			require.Equal(t, http.StatusForbidden, code)
			require.Equal(t, []resource{{ID: id, Role: "viewer"}}, get(member))
			c.expect(ctx, t, owner, http.MethodPut, memberPath, map[string]string{"role": "editor"}, 204)
			require.Equal(t, []resource{{ID: id, Role: "editor"}}, get(member))
			c.expect(ctx, t, owner, http.MethodDelete, memberPath, nil, 204)
			require.Empty(t, get(member))
		})
	}
}

func TestBusinessGatewayIdentity(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Owner")
	stranger := createSystemUser(ctx, t, "Stranger")
	for _, user := range []systemUser{owner, stranger} {
		c.grantModules(ctx, t, admin, user, "inventory", "recipes", "mealplanner", "shopping")
	}
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Рис " + uuid.NewString(), "unit": "g"}, 201)).ID
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Холодос"})
	recipe := c.createResource(ctx, t, owner, recipesPath, map[string]any{
		"name": "Рис", "description": "", "instructions": "Сварить", "servings": 1,
		"ingredients": []map[string]any{{"productId": product, "quantity": 100}},
	})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "План"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Список"})

	for _, path := range []string{
		inventoriesPath + "/" + inventory,
		recipesPath + "/" + recipe,
		plansPath + "/" + plan,
		shoppingListsPath + "/" + list,
	} {
		t.Run(path, func(t *testing.T) {
			// A valid session must not let a caller replace its resolved identity.
			code, _, err := c.call(ctx, stranger, http.MethodGet, path, nil,
				http.Header{"X-Auth-User": {owner.id, admin.id}})
			require.NoError(t, err)
			require.Equal(t, http.StatusNotFound, code)
			code, _, err = c.call(ctx, owner, http.MethodGet, path, nil,
				http.Header{"X-Auth-User": {stranger.id}})
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, code)
		})
	}
	code, _, err := c.call(ctx, stranger, http.MethodPost, productPath,
		map[string]string{"name": "Forbidden", "unit": "g"}, http.Header{"X-Auth-User": {admin.id}})
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, code)
	path := inventoriesPath + "/" + inventory
	for _, origins := range [][]string{{"https://example.org"}, {c.address, "https://example.org"}} {
		code, _, err = c.call(ctx, owner, http.MethodPatch, path,
			map[string]string{"name": "Forbidden"}, http.Header{"Origin": origins})
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, code)
	}
	resource := decodeJSON[struct{ Name string }](t, c.expect(ctx, t, owner, http.MethodGet, path, nil, 200))
	require.Equal(t, "Холодос", resource.Name)
}
