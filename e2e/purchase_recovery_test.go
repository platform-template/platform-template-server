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

func TestPurchaseRecoveryAfterInventoryConsumerStops(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "SilverName")
	member := createSystemUser(ctx, t, "Papich")
	c := newSystemHTTP(ctx, t)
	for _, user := range []systemUser{owner, member} {
		c.grantModules(ctx, t, admin, user, "inventory", "recipes", "mealplanner", "shopping", "access")
	}
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Рис для камбэка " + uuid.NewString(), "unit": "g"}, 201)).ID
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Холодос Величайшего"})
	foreign := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Чужой холодос"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Закуп на камбэк"})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "Питание на лейт"})
	recipe := c.createResource(ctx, t, owner, recipesPath, map[string]any{
		"name": "Рис для камбэка", "description": "", "instructions": "Сварить рис",
		"servings": 1, "ingredients": []map[string]any{{"productId": product, "quantity": 1000}},
	})
	c.share(ctx, t, owner, member, "inventory", inventory, "editor")
	c.share(ctx, t, owner, member, "shopping_list", list, "editor")
	c.share(ctx, t, owner, member, "meal_plan", plan, "editor")
	stockPath := inventoriesPath + "/" + inventory + "/stocks/" + product
	itemsPath := plansPath + "/" + plan + "/items"
	demandsPath := shoppingListsPath + "/" + list + "/demands"
	c.expect(ctx, t, owner, http.MethodPost, stockPath, nil, 201)
	c.expect(ctx, t, owner, http.MethodPost, stockPath+"/add", map[string]int{"quantity": 600}, 204)

	itemInput := map[string]any{
		"kind": "dish", "recipeId": recipe, "servings": 1, "scheduledAt": time.Now().Add(time.Hour).UTC(),
		"inventoryIds": []string{inventory}, "shoppingListId": list,
	}
	item := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodPost, itemsPath, itemInput, 201))
	itemPath := itemsPath + "/" + item.ID
	c.waitJSON(ctx, t, owner, itemPath, func(collected *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](collected, data)
		require.Equal(collected, "missing", actual.State)
		require.Len(collected, actual.Shortages, 1)
		require.EqualValues(collected, 400, actual.Shortages[0].Quantity)
	})
	var demand demandView
	c.waitJSON(ctx, t, member, demandsPath, func(collected *assert.CollectT, data []byte) {
		actual := decodeJSON[demandList](collected, data)
		require.Len(collected, actual.Demands, 1)
		demand = actual.Demands[0]
		require.EqualValues(collected, 400, demand.Remaining)
	})
	purchasePath := demandsPath + "/" + demand.ID + "/purchases"

	const consumer = "inventory-message-handler"
	require.NoError(t, env.StopService(ctx, consumer))
	t.Cleanup(func() { _ = env.StartService(context.Background(), consumer) })
	c.expect(ctx, t, member, http.MethodPost, purchasePath,
		map[string]any{"operationId": uuid.NewString(), "inventoryId": foreign, "quantity": 250}, 403)
	first := map[string]any{"operationId": uuid.NewString(), "inventoryId": inventory, "quantity": 250}
	second := map[string]any{"operationId": uuid.NewString(), "inventoryId": inventory, "quantity": 200}
	type response struct {
		code int
		data []byte
		err  error
	}
	responses := make(chan response, 2)
	for _, input := range []map[string]any{first, second} {
		go func(input map[string]any) {
			code, data, err := c.call(ctx, member, http.MethodPost, purchasePath, input, nil)
			responses <- response{code: code, data: data, err: err}
		}(input)
	}
	for range 2 {
		result := <-responses
		require.NoError(t, result.err)
		require.Equal(t, 202, result.code, "%s", result.data)
	}
	c.expect(ctx, t, member, http.MethodPost, purchasePath, first, 202)
	c.expect(ctx, t, member, http.MethodPost, purchasePath, map[string]any{
		"operationId": first["operationId"], "inventoryId": inventory, "quantity": 251,
	}, 400)
	actual := decodeJSON[demandList](t, c.expect(ctx, t, member, http.MethodGet, demandsPath, nil, 200))
	require.Len(t, actual.Demands, 1)
	require.EqualValues(t, 450, actual.Demands[0].Purchased)
	require.EqualValues(t, 450, actual.Demands[0].Pending)
	require.EqualValues(t, 400, actual.Demands[0].Remaining)
	require.Equal(t, stockView{Quantity: 600, ReservedQuantity: 600},
		decodeJSON[stockView](t, c.expect(ctx, t, owner, http.MethodGet, stockPath, nil, 200)))
	history := decodeJSON[purchaseHistoryView](t, c.expect(ctx, t, member, http.MethodGet, purchasePath, nil, 200))
	require.Len(t, history.Purchases, 2)
	for _, purchase := range history.Purchases {
		require.Equal(t, "pending", purchase.Status)
		require.Equal(t, "awaiting_allocation", purchase.AllocationStatus)
		require.Nil(t, purchase.ReservedQuantity)
	}

	// An accepted purchase is a durable business operation even if its actor
	// loses resource permissions while delivery is delayed.
	c.expect(ctx, t, owner, http.MethodPut, accessPath+"/inventory/"+inventory+"/members/"+member.id,
		map[string]string{"role": "viewer"}, 204)
	c.expect(ctx, t, member, http.MethodPost, purchasePath,
		map[string]any{"operationId": uuid.NewString(), "inventoryId": inventory, "quantity": 1}, 403)
	require.NoError(t, env.StartService(ctx, consumer))
	c.waitJSON(ctx, t, owner, itemPath, func(collected *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](collected, data)
		require.Equal(collected, "ready", actual.State)
		require.Equal(collected, item.Revision, actual.Revision)
		require.Empty(collected, actual.Shortages)
	})
	c.waitJSON(ctx, t, owner, demandsPath, func(collected *assert.CollectT, data []byte) {
		actual := decodeJSON[demandList](collected, data)
		require.Len(collected, actual.Demands, 1)
		require.EqualValues(collected, 450, actual.Demands[0].Purchased)
		require.Zero(collected, actual.Demands[0].Pending)
		require.Zero(collected, actual.Demands[0].Remaining)
	})
	c.waitJSON(ctx, t, owner, stockPath, func(collected *assert.CollectT, data []byte) {
		require.Equal(collected, stockView{Quantity: 1050, ReservedQuantity: 1000, Available: 50},
			decodeJSON[stockView](collected, data))
	})
	c.waitJSON(ctx, t, owner, purchasePath, func(collected *assert.CollectT, data []byte) {
		history := decodeJSON[purchaseHistoryView](collected, data)
		require.Len(collected, history.Purchases, 2)
		var reserved int64
		for _, purchase := range history.Purchases {
			require.Equal(collected, "replenished", purchase.Status)
			require.Equal(collected, "resolved", purchase.AllocationStatus)
			require.NotNil(collected, purchase.ReservedQuantity)
			require.LessOrEqual(collected, *purchase.ReservedQuantity, purchase.Quantity)
			require.NotEmpty(collected, purchase.ReservationID)
			reserved += *purchase.ReservedQuantity
		}
		require.EqualValues(collected, 400, reserved)
		require.NotEqual(collected, history.Purchases[0].ReservationID, history.Purchases[1].ReservationID)
	})
	c.expect(ctx, t, owner, http.MethodPost, itemPath+"/completion", nil, 204)
	c.waitJSON(ctx, t, owner, itemPath, func(collected *assert.CollectT, data []byte) {
		require.Equal(collected, "completed", decodeJSON[mealView](collected, data).State)
	})
	c.waitJSON(ctx, t, owner, stockPath, func(collected *assert.CollectT, data []byte) {
		require.Equal(collected, stockView{Quantity: 50, Available: 50}, decodeJSON[stockView](collected, data))
	})

	// Cancel a second meal before its accepted purchase can reach Inventory.
	next := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodPost, itemsPath, itemInput, 201))
	nextPath := itemsPath + "/" + next.ID
	c.waitJSON(ctx, t, owner, nextPath, func(collected *assert.CollectT, data []byte) {
		require.Equal(collected, "missing", decodeJSON[mealView](collected, data).State)
	})
	var nextDemand demandView
	c.waitJSON(ctx, t, owner, demandsPath, func(collected *assert.CollectT, data []byte) {
		actual := decodeJSON[demandList](collected, data)
		require.Len(collected, actual.Demands, 2)
		for _, candidate := range actual.Demands {
			if candidate.ID != demand.ID {
				nextDemand = candidate
			}
		}
		require.EqualValues(collected, 950, nextDemand.Remaining)
	})
	require.NoError(t, env.StopService(ctx, consumer))
	nextPurchasePath := demandsPath + "/" + nextDemand.ID + "/purchases"
	c.expect(ctx, t, owner, http.MethodPost, nextPurchasePath,
		map[string]any{"operationId": uuid.NewString(), "inventoryId": inventory, "quantity": 200}, 202)
	c.expect(ctx, t, owner, http.MethodPost, nextPath+"/cancellation", nil, 204)
	c.waitJSON(ctx, t, owner, demandsPath, func(collected *assert.CollectT, data []byte) {
		for _, candidate := range decodeJSON[demandList](collected, data).Demands {
			if candidate.ID == nextDemand.ID {
				require.True(collected, candidate.Cancelled)
				require.EqualValues(collected, 200, candidate.Pending)
				return
			}
		}
		require.Fail(collected, "cancelled demand missing")
	})
	require.NoError(t, env.StartService(ctx, consumer))
	c.waitJSON(ctx, t, owner, nextPath, func(collected *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](collected, data)
		require.Equal(collected, "cancelled", actual.State)
		require.Equal(collected, next.Revision, actual.Revision)
	})
	c.waitJSON(ctx, t, owner, stockPath, func(collected *assert.CollectT, data []byte) {
		require.Equal(collected, stockView{Quantity: 250, Available: 250}, decodeJSON[stockView](collected, data))
	})
	c.waitJSON(ctx, t, owner, demandsPath, func(collected *assert.CollectT, data []byte) {
		for _, candidate := range decodeJSON[demandList](collected, data).Demands {
			if candidate.ID == nextDemand.ID {
				require.True(collected, candidate.Cancelled)
				require.Zero(collected, candidate.Pending)
				require.Zero(collected, candidate.Remaining)
				return
			}
		}
		require.Fail(collected, "cancelled demand missing")
	})
	c.waitJSON(ctx, t, owner, nextPurchasePath, func(collected *assert.CollectT, data []byte) {
		history := decodeJSON[purchaseHistoryView](collected, data)
		require.Len(collected, history.Purchases, 1)
		purchase := history.Purchases[0]
		require.Equal(collected, "replenished", purchase.Status)
		require.Equal(collected, "resolved", purchase.AllocationStatus)
		require.NotNil(collected, purchase.ReservedQuantity)
		require.Zero(collected, *purchase.ReservedQuantity)
		require.Empty(collected, purchase.ReservationID)
	})
	// Subsequent planning and cancellation cannot rewrite the first meal's history.
	c.waitJSON(ctx, t, owner, purchasePath, func(collected *assert.CollectT, data []byte) {
		history := decodeJSON[purchaseHistoryView](collected, data)
		require.Len(collected, history.Purchases, 2)
		var reserved int64
		for _, purchase := range history.Purchases {
			require.Equal(collected, "replenished", purchase.Status)
			require.Equal(collected, "resolved", purchase.AllocationStatus)
			require.NotNil(collected, purchase.ReservedQuantity)
			require.NotNil(collected, purchase.AllocationVersion)
			require.NotEmpty(collected, purchase.ReservationID)
			reserved += *purchase.ReservedQuantity
		}
		require.EqualValues(collected, 400, reserved)
	})
}
