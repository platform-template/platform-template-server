//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"e2e/internal/helpers"
)

func TestManageMealPlan(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	user := suite.CreateUser(ctx, t, "Cook")
	c.GrantModules(ctx, t, admin, user, "inventory", "mealplanner", "shopping")
	product := c.CreateProduct(ctx, t, admin, "Rice")
	inventory := c.CreateResource(
		ctx,
		t,
		user,
		helpers.InventoriesPath,
		map[string]string{"name": "Fridge"},
	)
	list := c.CreateResource(
		ctx,
		t,
		user,
		helpers.ShoppingListsPath,
		map[string]string{"name": "Groceries"},
	)
	stockPath := helpers.InventoriesPath + "/" + inventory + "/stocks/" + product
	c.CreateStock(ctx, t, user, stockPath, 600)

	data := c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		helpers.PlansPath,
		map[string]string{"name": "Weekly plan"},
		http.StatusCreated,
	)
	plan := helpers.DecodeJSON[helpers.MealPlanView](t, data)
	require.NotEmpty(t, plan.ID)
	require.Equal(t, "Weekly plan", plan.Name)
	path := helpers.PlansPath + "/" + plan.ID
	require.Equal(t, plan, helpers.GetJSON[helpers.MealPlanView](ctx, t, c, user, path))

	c.Expect(
		ctx,
		t,
		user,
		http.MethodPatch,
		path,
		map[string]string{"name": "Dinner plan"},
		http.StatusNoContent,
	)
	plan.Name = "Dinner plan"
	require.Equal(t, plan, helpers.GetJSON[helpers.MealPlanView](ctx, t, c, user, path))
	plans := helpers.GetJSON[helpers.MealPlanListView](ctx, t, c, user, helpers.PlansPath)
	require.Equal(t, []helpers.MealPlanView{plan}, plans.Plans)

	scheduledAt := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	itemsPath := path + "/items"
	data = c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		itemsPath,
		map[string]any{
			"kind":           "product",
			"productId":      product,
			"quantity":       400,
			"scheduledAt":    scheduledAt,
			"inventoryIds":   []string{inventory},
			"shoppingListId": list,
		},
		http.StatusCreated,
	)
	item := helpers.DecodeJSON[helpers.CalendarItemView](t, data)
	require.NotEmpty(t, item.ID)
	require.Equal(t, plan.ID, item.PlanID)
	require.Equal(t, "product", item.Kind)
	require.True(t, scheduledAt.Equal(item.ScheduledAt))
	itemPath := itemsPath + "/" + item.ID

	item.State = "ready"
	helpers.WaitEqual(ctx, t, c, user, itemPath, item)

	interval := url.Values{
		"from": {scheduledAt.Format(time.RFC3339)},
		"to":   {scheduledAt.Add(time.Hour).Format(time.RFC3339)},
	}
	calendarPath := itemsPath + "?" + interval.Encode()
	calendar := helpers.GetJSON[helpers.CalendarView](ctx, t, c, user, calendarPath)
	require.Equal(t, []helpers.CalendarItemView{item}, calendar.Items)

	moved := scheduledAt.Add(2 * time.Hour)
	c.Expect(
		ctx,
		t,
		user,
		http.MethodPatch,
		itemPath,
		map[string]any{"scheduledAt": moved},
		http.StatusNoContent,
	)
	item.ScheduledAt = moved
	require.Equal(t, item, helpers.GetJSON[helpers.CalendarItemView](ctx, t, c, user, itemPath))
	calendar = helpers.GetJSON[helpers.CalendarView](ctx, t, c, user, calendarPath)
	require.Equal(t, []helpers.CalendarItemView{}, calendar.Items)

	interval.Set("from", moved.Format(time.RFC3339))
	interval.Set("to", moved.Add(time.Hour).Format(time.RFC3339))
	calendar = helpers.GetJSON[helpers.CalendarView](
		ctx,
		t,
		c,
		user,
		itemsPath+"?"+interval.Encode(),
	)
	require.Equal(t, []helpers.CalendarItemView{item}, calendar.Items)
}
