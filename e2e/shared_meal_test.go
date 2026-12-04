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

const (
	inventoriesPath   = "/inventory/api/public/v1/inventories"
	recipesPath       = "/recipes/api/public/v1/recipes"
	plansPath         = "/mealplanner/api/public/v1/meal-plans"
	shoppingListsPath = "/shopping/api/public/v1/shopping-lists"
)

func resourcePath(kind string) string {
	switch kind {
	case "inventory":
		return inventoriesPath
	case "recipe":
		return recipesPath
	case "meal_plan":
		return plansPath
	case "shopping_list":
		return shoppingListsPath
	default:
		panic("unknown resource type: " + kind)
	}
}

type identifier struct {
	ID string
}
type stockView struct {
	Quantity         int64
	ReservedQuantity int64
	Available        int64
}
type mealView struct {
	ID                 string
	Revision           string
	State              string
	ReservationVersion uint64
	Allocations        []allocationView
	Shortages          []struct {
		ProductID string
		Quantity  int64
	}
}
type allocationView struct {
	ReservationID string
	InventoryID   string
	ProductID     string
	Quantity      int64
}
type purchaseView struct {
	OperationID       string
	InventoryID       string
	ProductID         string
	Quantity          int64
	Status            string
	AllocationStatus  string
	ReservedQuantity  *int64
	AllocationVersion *uint64
	ReservationID     string
}
type purchaseHistoryView struct {
	Purchases []purchaseView
}
type demandView struct {
	ID        string
	ProductID string
	Automatic bool
	Required  int64
	Remaining int64
	Purchased int64
	Pending   int64
	Cancelled bool
}
type demandList struct {
	Demands []demandView
}

func (c systemHTTP) createResource(ctx context.Context, t *testing.T, owner systemUser, path string, input any) string {
	t.Helper()
	id := decodeJSON[identifier](t, c.expect(ctx, t, owner, http.MethodPost, path, input, 201)).ID
	require.NotEmpty(t, id)
	// The first owner is created in the same transaction as the resource.
	require.Equal(t, id, decodeJSON[identifier](t, c.expect(ctx, t, owner, http.MethodGet, path+"/"+id, nil, 200)).ID)
	return id
}

func (c systemHTTP) share(
	ctx context.Context, t *testing.T, owner, member systemUser, resourceType, id, role string,
) {
	t.Helper()
	c.expect(ctx, t, owner, http.MethodPost, resourcePath(resourceType)+"/"+id+"/members",
		map[string]string{"userId": member.id, "role": role}, http.StatusNoContent)
}

func TestSharedMealPurchaseAndCooking(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Papich")
	member := createSystemUser(ctx, t, "VJLink")
	c := newSystemHTTP(ctx, t)
	for _, user := range []systemUser{owner, member} {
		c.grantModules(ctx, t, admin, user, "inventory", "recipes", "mealplanner", "shopping")
	}

	product := decodeJSON[identifier](t, c.expect(ctx, t, admin, http.MethodPost, productPath,
		map[string]string{"name": "Рис для соло-керри " + uuid.NewString(), "unit": "g"}, 201)).ID
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Холодос Величайшего"})
	list := c.createResource(ctx, t, owner, shoppingListsPath, map[string]string{"name": "Закуп на лейт"})
	plan := c.createResource(ctx, t, owner, plansPath, map[string]string{"name": "Питание на 1000 MMR"})
	recipe := c.createResource(ctx, t, owner, recipesPath, map[string]any{
		"name": "Рис для хайграунда", "description": "", "instructions": "Сварить рис",
		"servings": 1, "ingredients": []map[string]any{{"productId": product, "quantity": 1000}},
	})
	inventoryPath := inventoriesPath + "/" + inventory
	stockPath := inventoryPath + "/stocks/" + product
	planPath := plansPath + "/" + plan
	listPath := shoppingListsPath + "/" + list
	c.expect(ctx, t, member, http.MethodGet, inventoryPath, nil, http.StatusNotFound)
	c.expect(ctx, t, admin, http.MethodGet, inventoryPath, nil, http.StatusNotFound)
	c.share(ctx, t, owner, member, "inventory", inventory, "viewer")
	c.expect(ctx, t, member, http.MethodGet, inventoryPath, nil, http.StatusOK)
	c.expect(
		ctx,
		t,
		member,
		http.MethodPatch,
		inventoryPath,
		map[string]string{"name": "Forbidden"},
		http.StatusNotFound,
	)
	c.expect(ctx, t, owner, http.MethodPut, inventoriesPath+"/"+inventory+"/members/"+member.id,
		map[string]string{"role": "editor"}, http.StatusNoContent)
	c.share(ctx, t, owner, member, "shopping_list", list, "editor")
	c.share(ctx, t, owner, member, "meal_plan", plan, "editor")

	c.expect(ctx, t, owner, http.MethodPost, stockPath, nil, 201)
	c.expect(ctx, t, owner, http.MethodPost, stockPath+"/add", map[string]int{"quantity": 600}, 204)
	item := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodPost, planPath+"/items", map[string]any{
		"kind": "dish", "recipeId": recipe, "servings": 1, "scheduledAt": time.Now().Add(time.Hour).UTC(),
		"inventoryIds": []string{inventory}, "shoppingListId": list,
	}, 201))
	itemPath := planPath + "/items/" + item.ID
	var original allocationView
	c.waitJSON(ctx, t, owner, itemPath, func(collected *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](collected, data)
		require.Equal(collected, "missing", actual.State)
		require.Len(collected, actual.Shortages, 1)
		require.EqualValues(collected, 400, actual.Shortages[0].Quantity)
		require.Len(collected, actual.Allocations, 1)
		original = actual.Allocations[0]
		require.EqualValues(collected, 600, original.Quantity)
		require.EqualValues(collected, 1, actual.ReservationVersion)
	})
	c.waitJSON(ctx, t, owner, stockPath, func(collected *assert.CollectT, data []byte) {
		require.Equal(
			collected,
			stockView{Quantity: 600, ReservedQuantity: 600},
			decodeJSON[stockView](collected, data),
		)
	})
	demandPath := listPath + "/demands"
	var demand demandView
	c.waitJSON(ctx, t, member, demandPath, func(collected *assert.CollectT, data []byte) {
		actual := decodeJSON[demandList](collected, data)
		require.Len(collected, actual.Demands, 1)
		require.True(collected, actual.Demands[0].Automatic)
		require.EqualValues(collected, 400, actual.Demands[0].Remaining)
		demand = actual.Demands[0]
	})
	purchasePath := demandPath + "/" + demand.ID + "/purchases"
	c.expect(ctx, t, member, http.MethodPatch, demandPath+"/"+demand.ID,
		map[string]int64{"quantity": demand.Required}, http.StatusBadRequest)
	operations := make(map[string]int64)
	for _, quantity := range []int{250, 200} {
		input := map[string]any{"operationId": uuid.NewString(), "inventoryId": inventory, "quantity": quantity}
		operations[input["operationId"].(string)] = int64(quantity)
		c.expect(ctx, t, member, http.MethodPost, purchasePath, input, 202)
		// An identical operation is idempotent across Shopping and Inventory.
		c.expect(ctx, t, member, http.MethodPost, purchasePath, input, 202)
		if quantity == 250 {
			c.waitJSON(ctx, t, owner, stockPath, func(collected *assert.CollectT, data []byte) {
				require.Equal(
					collected,
					stockView{Quantity: 850, ReservedQuantity: 850},
					decodeJSON[stockView](collected, data),
				)
			})
			c.waitJSON(ctx, t, member, demandPath, func(collected *assert.CollectT, data []byte) {
				actual := decodeJSON[demandList](collected, data)
				require.Len(collected, actual.Demands, 1)
				require.EqualValues(collected, 150, actual.Demands[0].Remaining)
			})
		}
	}
	var ready mealView
	c.waitJSON(ctx, t, owner, itemPath, func(collected *assert.CollectT, data []byte) {
		actual := decodeJSON[mealView](collected, data)
		require.Equal(collected, "ready", actual.State)
		require.Equal(collected, item.Revision, actual.Revision)
		require.Empty(collected, actual.Shortages)
		require.EqualValues(collected, 3, actual.ReservationVersion)
		require.Len(collected, actual.Allocations, 3)
		require.Contains(collected, actual.Allocations, original)
		ready = actual
	})
	c.waitJSON(ctx, t, member, stockPath, func(collected *assert.CollectT, data []byte) {
		require.Equal(
			collected,
			stockView{Quantity: 1050, ReservedQuantity: 1000, Available: 50},
			decodeJSON[stockView](collected, data),
		)
	})
	var attributed purchaseHistoryView
	c.waitJSON(ctx, t, member, purchasePath, func(collected *assert.CollectT, data []byte) {
		history := decodeJSON[purchaseHistoryView](collected, data)
		require.Len(collected, history.Purchases, 2)
		var quantity, reserved int64
		seen := make(map[string]bool)
		for _, purchase := range history.Purchases {
			require.Equal(collected, "replenished", purchase.Status)
			require.Equal(collected, "resolved", purchase.AllocationStatus)
			require.NotNil(collected, purchase.ReservedQuantity)
			require.NotNil(collected, purchase.AllocationVersion)
			require.Equal(collected, operations[purchase.OperationID], purchase.Quantity)
			require.NotEmpty(collected, purchase.ReservationID)
			require.False(collected, seen[purchase.ReservationID])
			seen[purchase.ReservationID] = true
			want, version := int64(250), uint64(2)
			if purchase.Quantity == 200 {
				want, version = 150, 3
			}
			require.Equal(collected, want, *purchase.ReservedQuantity)
			require.Equal(collected, version, *purchase.AllocationVersion)
			require.Contains(collected, ready.Allocations, allocationView{
				ReservationID: purchase.ReservationID, InventoryID: inventory,
				ProductID: product, Quantity: want,
			})
			quantity += purchase.Quantity
			reserved += *purchase.ReservedQuantity
		}
		require.EqualValues(collected, 450, quantity)
		require.EqualValues(collected, 400, reserved)
		attributed = history
	})
	c.expect(ctx, t, member, http.MethodPost, itemPath+"/completion", nil, 204)
	c.waitJSON(ctx, t, owner, itemPath, func(collected *assert.CollectT, data []byte) {
		require.Equal(collected, "completed", decodeJSON[mealView](collected, data).State)
	})
	c.waitJSON(ctx, t, owner, stockPath, func(collected *assert.CollectT, data []byte) {
		require.Equal(collected, stockView{Quantity: 50, Available: 50}, decodeJSON[stockView](collected, data))
	})
	// Completing a meal consumes stock, not the evidence of its purchase allocations.
	completed := decodeJSON[mealView](t, c.expect(ctx, t, owner, http.MethodGet, itemPath, nil, 200))
	require.Equal(t, ready.Revision, completed.Revision)
	require.Equal(t, ready.ReservationVersion, completed.ReservationVersion)
	require.ElementsMatch(t, ready.Allocations, completed.Allocations)
	history := decodeJSON[purchaseHistoryView](t, c.expect(ctx, t, member, http.MethodGet, purchasePath, nil, 200))
	require.ElementsMatch(t, attributed.Purchases, history.Purchases)
	checkMealAuditAndNotifications(ctx, t, c, admin, owner, member, item.ID, demand.ID)
}
