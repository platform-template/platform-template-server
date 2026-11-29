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

func TestConcurrentMealTerminalOperations(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Cook")
	c := newSystemHTTP(ctx, t)
	c.grantModules(ctx, t, admin, owner, "inventory", "mealplanner", "shopping")
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Concurrent meal " + uuid.NewString(), "unit": "g"}, 201)).ID
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Stock"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Shopping"})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "Plan"})
	stockPath := inventoriesPath + "/" + inventory + "/stocks/" + product
	c.expect(ctx, t, owner, http.MethodPost, stockPath, nil, 201)
	c.expect(ctx, t, owner, http.MethodPost, stockPath+"/add", map[string]int{"quantity": 600}, 204)
	itemsPath := plansPath + "/" + plan + "/items"
	when := time.Now().UTC().Truncate(time.Second)
	input := map[string]any{
		"kind": "product", "productId": product, "quantity": 200,
		"scheduledAt": when, "inventoryIds": []string{inventory}, "shoppingListId": list,
	}
	item := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodPost, itemsPath, input, 201))
	path := itemsPath + "/" + item.ID
	c.waitJSON(ctx, t, owner, path, func(a *assert.CollectT, data []byte) {
		require.Equal(a, "ready", decodeJSON[mealView](a, data).State)
	})
	c.waitJSON(ctx, t, owner, stockPath, func(a *assert.CollectT, data []byte) {
		require.Equal(
			a,
			stockView{Quantity: 600, ReservedQuantity: 200, Available: 400},
			decodeJSON[stockView](a, data),
		)
	})

	type operation struct {
		method string
		path   string
		body   any
	}
	type response struct {
		index int
		code  int
		data  []byte
		err   error
	}
	moved := when.Add(time.Hour)
	operations := []operation{
		{method: http.MethodPost, path: path + "/completion"},
		{method: http.MethodPost, path: path + "/cancellation"},
		{method: http.MethodPatch, path: path, body: map[string]any{"scheduledAt": moved}},
	}
	start := make(chan struct{})
	responses := make(chan response, len(operations))
	for index, op := range operations {
		go func() {
			<-start
			code, data, err := c.call(ctx, owner, op.method, op.path, op.body, nil)
			responses <- response{index: index, code: code, data: data, err: err}
		}()
	}
	close(start)
	var codes [3]int
	for range operations {
		result := <-responses
		require.NoError(t, result.err)
		require.Contains(t, []int{204, 400, 409}, result.code, "%s", result.data)
		codes[result.index] = result.code
	}
	require.False(t, codes[0] == 204 && codes[1] == 204, "completion and cancellation cannot both win")
	// A reschedule can win the optimistic update before either terminal action.
	// Retry only a rejected terminal operation, never both.
	if codes[0] != 204 && codes[1] != 204 {
		c.expect(ctx, t, owner, http.MethodPost, path+"/completion", nil, 204)
		codes[0] = 204
	}
	wantState, wantStock := "cancelled", int64(600)
	if codes[0] == 204 {
		wantState, wantStock = "completed", 400
	}
	var terminal struct {
		mealView
		ScheduledAt time.Time
	}
	c.waitJSON(ctx, t, owner, path, func(a *assert.CollectT, data []byte) {
		terminal = decodeJSON[struct {
			mealView
			ScheduledAt time.Time
		}](a, data)
		require.Equal(a, wantState, terminal.State)
		require.Equal(a, item.Revision, terminal.Revision)
	})
	wantTime := when
	if codes[2] == 204 {
		wantTime = moved
	}
	require.True(t, terminal.ScheduledAt.Equal(wantTime))
	c.expect(ctx, t, owner, http.MethodPatch, path, map[string]any{"scheduledAt": wantTime}, 400)
	input["scheduledAt"] = wantTime
	c.expect(ctx, t, owner, http.MethodPut, path+"?revision="+item.Revision, input, 400)
	if wantState == "completed" {
		c.expect(ctx, t, owner, http.MethodPost, path+"/completion", nil, 204)
		c.expect(ctx, t, owner, http.MethodPost, path+"/cancellation", nil, 400)
	} else {
		c.expect(ctx, t, owner, http.MethodPost, path+"/cancellation", nil, 204)
		c.expect(ctx, t, owner, http.MethodPost, path+"/completion", nil, 400)
	}
	c.waitJSON(ctx, t, owner, stockPath, func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: wantStock, Available: wantStock}, decodeJSON[stockView](a, data))
	})
}
