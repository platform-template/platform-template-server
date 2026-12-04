//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Public contract limits are intentionally independent of the server implementation.
const (
	numericMaxQuantity = int64(1_000_000_000)
	numericMaxServings = int64(10_000)
	numericScaled      = int64(10_000_000_000_000)
)

type numericFixture struct {
	ctx     context.Context
	http    systemHTTP
	owner   systemUser
	product string
}

func newNumericFixture(t *testing.T, modules ...string) numericFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	t.Cleanup(cancel)
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Numeric")
	c := newSystemHTTP(ctx, t)
	c.grantModules(ctx, t, admin, owner, modules...)
	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Numeric fixture " + uuid.NewString(), "unit": "g"}, http.StatusCreated)).ID
	return numericFixture{ctx: ctx, http: c, owner: owner, product: product}
}

func invalidNumericValues(max int64) []json.Number {
	return []json.Number{
		"0", "-1", "1.5", json.Number(strconv.FormatInt(max, 10) + ".0000000000000001"),
		json.Number(strconv.FormatInt(max+1, 10)),
		"9007199254740993", "9223372036854775808",
	}
}

func TestInventoryPublicNumericLimits(t *testing.T) {
	f := newNumericFixture(t, "inventory")
	c, ctx, owner := f.http, f.ctx, f.owner
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Numeric stock"})
	path := inventoriesPath + "/" + inventory + "/stocks/" + f.product
	c.expect(ctx, t, owner, http.MethodPost, path, nil, http.StatusCreated)

	// Accumulated stock may exceed the single-command limit and the int32 range.
	for range 3 {
		c.expect(ctx, t, owner, http.MethodPost, path+"/add",
			map[string]int64{"quantity": numericMaxQuantity}, http.StatusNoContent)
	}
	for _, quantity := range invalidNumericValues(numericMaxQuantity) {
		for _, operation := range []string{"add", "remove"} {
			c.expect(ctx, t, owner, http.MethodPost, path+"/"+operation,
				map[string]json.Number{"quantity": quantity}, http.StatusBadRequest)
		}
	}
	stock := decodeJSON[stockView](t, c.expect(ctx, t, owner, http.MethodGet, path, nil, http.StatusOK))
	require.Equal(t, stockView{Quantity: 3 * numericMaxQuantity, Available: 3 * numericMaxQuantity}, stock)

	c.expect(ctx, t, owner, http.MethodPost, path+"/remove",
		map[string]int64{"quantity": numericMaxQuantity}, http.StatusNoContent)
	c.expect(ctx, t, owner, http.MethodPost, path+"/add",
		map[string]int64{"quantity": 1}, http.StatusNoContent)
	c.expect(ctx, t, owner, http.MethodPost, path+"/remove",
		map[string]int64{"quantity": 1}, http.StatusNoContent)
	stock = decodeJSON[stockView](t, c.expect(ctx, t, owner, http.MethodGet, path, nil, http.StatusOK))
	require.Equal(t, stockView{Quantity: 2 * numericMaxQuantity, Available: 2 * numericMaxQuantity}, stock)
	c.expect(ctx, t, owner, http.MethodGet, productPath+"?offset=2147483648", nil, http.StatusBadRequest)
}

type numericIngredient struct {
	ProductID string
	Quantity  int64
}

type numericRecipe struct {
	ID          string
	Servings    int64
	Ingredients []numericIngredient
}

func numericRecipeInput(product string, servings, quantity json.Number) map[string]any {
	return map[string]any{
		"name": "Numeric recipe", "description": "", "instructions": "",
		"servings":    servings,
		"ingredients": []map[string]any{{"productId": product, "quantity": quantity}},
	}
}

func TestRecipesPublicNumericLimits(t *testing.T) {
	f := newNumericFixture(t, "inventory", "recipes")
	c, ctx, owner := f.http, f.ctx, f.owner
	maxQuantity := json.Number(strconv.FormatInt(numericMaxQuantity, 10))
	maxServings := json.Number(strconv.FormatInt(numericMaxServings, 10))

	for _, value := range invalidNumericValues(numericMaxQuantity) {
		c.expect(ctx, t, owner, http.MethodPost, recipesPath,
			numericRecipeInput(f.product, "1", value), http.StatusBadRequest)
	}
	for _, value := range invalidNumericValues(numericMaxServings) {
		c.expect(ctx, t, owner, http.MethodPost, recipesPath,
			numericRecipeInput(f.product, value, "1"), http.StatusBadRequest)
	}
	recipe := c.createResource(ctx, t, owner, recipesPath, numericRecipeInput(f.product, "1", maxQuantity))
	path := recipesPath + "/" + recipe
	for _, value := range invalidNumericValues(numericMaxServings) {
		c.expect(ctx, t, owner, http.MethodGet, path+"/ingredients?servings="+value.String(),
			nil, http.StatusBadRequest)
		c.expect(ctx, t, owner, http.MethodPut, path,
			numericRecipeInput(f.product, value, maxQuantity), http.StatusBadRequest)
	}
	c.expect(ctx, t, owner, http.MethodPut, path,
		numericRecipeInput(f.product, "1", "1000000001"), http.StatusBadRequest)

	// Read exact scaled amounts rather than decoding JSON numbers via float64.
	scaled := decodeJSON[numericRecipe](t, c.expect(ctx, t, owner, http.MethodGet,
		path+"/ingredients?servings=10000", nil, http.StatusOK))
	require.Equal(t, []numericIngredient{{ProductID: f.product, Quantity: numericScaled}}, scaled.Ingredients)
	actual := decodeJSON[numericRecipe](t, c.expect(ctx, t, owner, http.MethodGet, path, nil, http.StatusOK))
	require.EqualValues(t, 1, actual.Servings)
	require.Equal(t, []numericIngredient{{ProductID: f.product, Quantity: numericMaxQuantity}}, actual.Ingredients)

	c.expect(ctx, t, owner, http.MethodPut, path,
		numericRecipeInput(f.product, maxServings, maxQuantity), http.StatusNoContent)
	actual = decodeJSON[numericRecipe](t, c.expect(ctx, t, owner, http.MethodGet, path, nil, http.StatusOK))
	require.Equal(t, numericMaxServings, actual.Servings)
	require.Equal(t, []numericIngredient{{ProductID: f.product, Quantity: numericMaxQuantity}}, actual.Ingredients)
	c.expect(ctx, t, owner, http.MethodGet, recipesPath+"?offset=2147483648", nil, http.StatusBadRequest)
}

func TestMealPlannerPublicNumericLimits(t *testing.T) {
	f := newNumericFixture(t, "inventory", "recipes", "mealplanner", "shopping")
	c, ctx, owner := f.http, f.ctx, f.owner
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Numeric stock"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Numeric list"})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "Numeric plan"})
	recipe := c.createResource(ctx, t, owner, recipesPath, numericRecipeInput(f.product, "1", "1000000000"))
	itemsPath := plansPath + "/" + plan + "/items"
	input := map[string]any{
		"kind": "product", "productId": f.product,
		"scheduledAt": time.Now().UTC(), "inventoryIds": []string{inventory}, "shoppingListId": list,
	}

	for _, value := range invalidNumericValues(numericMaxQuantity) {
		input["quantity"] = value
		c.expect(ctx, t, owner, http.MethodPost, itemsPath, input, http.StatusBadRequest)
	}
	input["quantity"] = numericMaxQuantity
	item := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodPost, itemsPath, input, http.StatusCreated))
	path := itemsPath + "/" + item.ID
	c.waitJSON(ctx, t, owner, path, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](a, data)
		require.Equal(a, "missing", actual.State)
		require.Len(a, actual.Shortages, 1)
		require.Equal(a, numericMaxQuantity, actual.Shortages[0].Quantity)
	})
	input["quantity"] = numericMaxQuantity + 1
	c.expect(ctx, t, owner, http.MethodPut, path+"?revision="+item.Revision, input, http.StatusBadRequest)
	actual := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodGet, path, nil, http.StatusOK))
	require.Equal(t, item.Revision, actual.Revision)
	require.Len(t, actual.Shortages, 1)
	require.Equal(t, numericMaxQuantity, actual.Shortages[0].Quantity)

	delete(input, "productId")
	delete(input, "quantity")
	input["kind"] = "dish"
	input["recipeId"] = recipe
	for _, value := range invalidNumericValues(numericMaxServings) {
		input["servings"] = value
		c.expect(ctx, t, owner, http.MethodPost, itemsPath, input, http.StatusBadRequest)
	}
	input["servings"] = numericMaxServings
	dish := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodPost, itemsPath, input, http.StatusCreated))
	dishPath := itemsPath + "/" + dish.ID
	c.waitJSON(ctx, t, owner, dishPath, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](a, data)
		require.Equal(a, "missing", actual.State)
		require.Len(a, actual.Shortages, 1)
		require.Equal(a, numericScaled, actual.Shortages[0].Quantity)
	})
	input["servings"] = numericMaxServings + 1
	c.expect(ctx, t, owner, http.MethodPut, dishPath+"?revision="+dish.Revision, input, http.StatusBadRequest)
	actual = decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodGet, dishPath, nil, http.StatusOK))
	require.Equal(t, dish.Revision, actual.Revision)
	require.Len(t, actual.Shortages, 1)
	require.Equal(t, numericScaled, actual.Shortages[0].Quantity)

	// The scaled quantity must remain exact after the Saga projects the shortage into Shopping.
	demandsPath := shoppingListsPath + "/" + list + "/demands"
	c.waitJSON(ctx, t, owner, demandsPath, func(a *assert.CollectT, data []byte) {
		demands := decodeJSON[demandList](a, data).Demands
		require.Len(a, demands, 2)
		quantities := make([]int64, 0, len(demands))
		for _, demand := range demands {
			require.True(a, demand.Automatic)
			require.Equal(a, f.product, demand.ProductID)
			require.Equal(a, demand.Required, demand.Remaining)
			quantities = append(quantities, demand.Required)
		}
		require.ElementsMatch(a, []int64{numericMaxQuantity, numericScaled}, quantities)
	})
}

func TestShoppingPublicNumericLimits(t *testing.T) {
	f := newNumericFixture(t, "inventory", "shopping")
	c, ctx, owner := f.http, f.ctx, f.owner
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Numeric stock"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Numeric list"})
	demandsPath := shoppingListsPath + "/" + list + "/demands"
	for _, value := range invalidNumericValues(numericMaxQuantity) {
		c.expect(ctx, t, owner, http.MethodPost, demandsPath,
			map[string]any{"productId": f.product, "quantity": value}, http.StatusBadRequest)
	}
	demand := decodeJSON[demandView](t, c.expect(ctx, t, owner, http.MethodPost, demandsPath,
		map[string]any{"productId": f.product, "quantity": 1}, http.StatusCreated))
	require.EqualValues(t, 1, demand.Required)
	path := demandsPath + "/" + demand.ID
	for _, value := range invalidNumericValues(numericMaxQuantity) {
		c.expect(ctx, t, owner, http.MethodPatch, path,
			map[string]json.Number{"quantity": value}, http.StatusBadRequest)
	}
	demands := decodeJSON[demandList](t, c.expect(ctx, t, owner, http.MethodGet, demandsPath, nil, http.StatusOK))
	require.Len(t, demands.Demands, 1)
	require.EqualValues(t, 1, demands.Demands[0].Required)

	c.expect(ctx, t, owner, http.MethodPatch, path,
		map[string]int64{"quantity": numericMaxQuantity}, http.StatusNoContent)
	purchasePath := path + "/purchases"
	operation := uuid.NewString()
	input := map[string]any{"operationId": operation, "inventoryId": inventory}
	for _, value := range invalidNumericValues(numericMaxQuantity) {
		input["quantity"] = value
		c.expect(ctx, t, owner, http.MethodPost, purchasePath, input, http.StatusBadRequest)
	}
	history := decodeJSON[purchaseHistoryView](
		t,
		c.expect(ctx, t, owner, http.MethodGet, purchasePath, nil, http.StatusOK),
	)
	require.Empty(t, history.Purchases)
	demands = decodeJSON[demandList](t, c.expect(ctx, t, owner, http.MethodGet, demandsPath, nil, http.StatusOK))
	require.Len(t, demands.Demands, 1)
	require.Equal(t, numericMaxQuantity, demands.Demands[0].Required)
	require.Zero(t, demands.Demands[0].Purchased)

	// The rejected operation ID must remain reusable. An exact accepted retry
	// must not replenish twice, even at the maximum command quantity.
	input["quantity"] = numericMaxQuantity
	c.expect(ctx, t, owner, http.MethodPost, purchasePath, input, http.StatusAccepted)
	c.expect(ctx, t, owner, http.MethodPost, purchasePath, input, http.StatusAccepted)
	input["quantity"] = numericMaxQuantity - 1
	c.expect(ctx, t, owner, http.MethodPost, purchasePath, input, http.StatusBadRequest)
	c.waitJSON(ctx, t, owner, purchasePath, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[purchaseHistoryView](a, data)
		require.Len(a, actual.Purchases, 1)
		require.Equal(a, operation, actual.Purchases[0].OperationID)
		require.Equal(a, numericMaxQuantity, actual.Purchases[0].Quantity)
		require.Equal(a, "replenished", actual.Purchases[0].Status)
	})
	stockPath := inventoriesPath + "/" + inventory + "/stocks/" + f.product
	c.waitJSON(ctx, t, owner, stockPath, func(a *assert.CollectT, data []byte) {
		require.Equal(a, stockView{Quantity: numericMaxQuantity, Available: numericMaxQuantity},
			decodeJSON[stockView](a, data))
	})
	c.waitJSON(ctx, t, owner, demandsPath, func(a *assert.CollectT, data []byte) {
		actual := decodeJSON[demandList](a, data)
		require.Len(a, actual.Demands, 1)
		require.Equal(a, numericMaxQuantity, actual.Demands[0].Purchased)
		require.Zero(a, actual.Demands[0].Remaining)
		require.Zero(a, actual.Demands[0].Pending)
	})
}
