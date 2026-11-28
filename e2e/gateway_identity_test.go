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
	code, _, err = c.call(ctx, owner, http.MethodPatch, inventoriesPath+"/"+inventory,
		map[string]string{"name": "Forbidden"}, http.Header{"Origin": {"https://example.org"}})
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, code)
}
