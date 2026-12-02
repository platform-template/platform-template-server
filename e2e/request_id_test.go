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

func TestRequestIDPropagation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Correlation owner")
	c.grantModules(ctx, t, admin, owner, "inventory", "mealplanner", "shopping", "recipes")

	forged := uuid.NewString()
	spoofed := http.Header{
		"X-Request-ID":               {forged, forged},
		"X-Request-Context":          {forged},
		"X-Internal-Request-Context": {forged},
	}
	request := func(user systemUser, method, path string, body any, status int) ([]byte, string) {
		t.Helper()
		code, data, headers, err := c.callWithHeaders(ctx, user, method, path, body, spoofed)
		require.NoError(t, err)
		require.Equal(t, status, code, "%s: %s", path, data)
		ids := headers.Values("X-Request-ID")
		require.Len(t, ids, 1)
		id, err := uuid.Parse(ids[0])
		require.NoError(t, err)
		require.NotEqual(t, uuid.Nil, id)
		require.NotEqual(t, forged, ids[0])
		require.Empty(t, headers.Get("X-Request-Context"))
		require.Empty(t, headers.Get("X-Internal-Request-Context"))
		return data, ids[0]
	}

	_, denied := request(systemUser{}, http.MethodGet, inventoriesPath, nil, http.StatusUnauthorized)
	_, forbidden := request(owner, http.MethodGet, auditPath, nil, http.StatusForbidden)
	require.NotEqual(t, denied, forbidden)
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Rice " + uuid.NewString(), "unit": "g"}, 201)).ID
	body, creationID := request(
		owner,
		http.MethodPost,
		inventoriesPath,
		map[string]string{"name": "Correlated inventory"},
		201,
	)
	inventory := decodeJSON[identifier](t, body).ID
	c.waitJSON(ctx, t, owner, inventoriesPath+"/"+inventory, func(_ *assert.CollectT, _ []byte) {})
	assertRequestAudit(ctx, t, c, admin, creationID, "inventory.created", "access.owner_registered")

	// Home performs nested requests through the same Gateway. The BFF checks
	// that every nested response carries the originating identifier.
	_, homeID := request(owner, http.MethodGet, "/bff/api/public/v1/home", nil, 200)
	require.NotEqual(t, creationID, homeID)
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "Correlated plan"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Correlated list"})
	recipe := c.createResource(ctx, t, owner, recipesPath, map[string]any{
		"name": "Rice", "description": "", "instructions": "Cook", "servings": 1,
		"ingredients": []map[string]any{{"productId": product, "quantity": 100}},
	})
	stockPath := inventoriesPath + "/" + inventory + "/stocks/" + product
	c.expect(ctx, t, owner, http.MethodPost, stockPath, nil, 201)
	c.expect(ctx, t, owner, http.MethodPost, stockPath+"/add", map[string]int{"quantity": 100}, 204)

	// Exercise durable request metadata: commit the command with Inventory's
	// consumer offline and only resume it after the HTTP response was received.
	const consumer = "inventory-message-handler"
	require.NoError(t, env.StopService(ctx, consumer))
	t.Cleanup(func() { _ = env.StartService(context.Background(), consumer) })
	body, schedulingID := request(owner, http.MethodPost, plansPath+"/"+plan+"/items", map[string]any{
		"kind": "dish", "recipeId": recipe, "servings": 1, "scheduledAt": time.Now().Add(time.Hour).UTC(),
		"inventoryIds": []string{inventory}, "shoppingListId": list,
	}, 201)
	item := decodeJSON[mealView](t, body)
	require.NotEqual(t, homeID, schedulingID)
	assertRequestAudit(ctx, t, c, admin, schedulingID, "meal_item.planning_requested")
	require.NoError(t, env.StartService(ctx, consumer))
	c.waitJSON(ctx, t, owner, plansPath+"/"+plan+"/items/"+item.ID, func(collected *assert.CollectT, data []byte) {
		require.Equal(collected, "ready", decodeJSON[mealView](collected, data).State)
	})
	assertRequestAudit(ctx, t, c, admin, schedulingID,
		"meal_item.planning_requested", "allocation.completed", "meal_item.allocation_updated")
}

func assertRequestAudit(
	ctx context.Context,
	t *testing.T,
	c systemHTTP,
	admin systemUser,
	id string,
	actions ...string,
) {
	t.Helper()
	query := url.Values{"requestId": {id}}
	c.waitJSON(ctx, t, admin, auditPath+"?"+query.Encode(), func(collected *assert.CollectT, data []byte) {
		response := decodeJSON[struct {
			Entries []struct {
				RequestID     string
				EventID       string
				CorrelationID string
				Action        string
			}
		}](collected, data)
		found := make(map[string]bool)
		for _, entry := range response.Entries {
			require.Equal(collected, id, entry.RequestID)
			require.NotEqual(collected, id, entry.EventID)
			require.NotEmpty(collected, entry.CorrelationID)
			found[entry.Action] = true
		}
		for _, action := range actions {
			require.True(collected, found[action], "missing audit action %s for %s", action, id)
		}
	})
}
