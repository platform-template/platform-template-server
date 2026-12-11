package domain

import (
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"
)

const routeWeek = "2026-12-14"

func TestValidWeekStart(t *testing.T) {
	require.True(t, ValidWeekStart(routeWeek))
	for _, invalid := range []string{"", "2026-12-15", "2026-12-7", "2026-02-30", "2026-12-14T00:00:00Z", "0001-01-01"} {
		require.False(t, ValidWeekStart(invalid), invalid)
	}
}

func TestWeeklyShoppingRouteRemainsStableAfterBinding(t *testing.T) {
	item, err := NewItem(ItemData{
		ID:           uuid.New(),
		PlanID:       uuid.New(),
		Revision:     uuid.New(),
		Kind:         Product,
		ScheduledAt:  time.Now(),
		InventoryIDs: []uuid.UUID{uuid.New()},
		Ingredients: []Ingredient{
			{
				ProductID: uuid.New(),
				Quantity:  1,
			},
		},
		WeekStart: routeWeek,
	})
	require.NoError(t, err)
	listID := uuid.New()
	before := item.Data()
	require.Empty(t, before.EventShoppingListID())
	require.True(t, before.MatchesShoppingRoute(routeWeek, uuid.Nil()))
	require.False(t, before.MatchesShoppingRoute(routeWeek, listID))
	changed, err := item.BindShoppingList(routeWeek, listID)
	require.NoError(t, err)
	require.True(t, changed)
	after := item.Data()
	require.Equal(t, listID, after.ShoppingListID)
	require.Empty(t, after.EventShoppingListID())
	require.True(t, after.MatchesShoppingRoute(routeWeek, uuid.Nil()))
	require.False(t, after.MatchesShoppingRoute("", listID))
	changed, err = item.BindShoppingList(routeWeek, listID)
	require.NoError(t, err)
	require.False(t, changed)
	_, err = item.BindShoppingList(routeWeek, uuid.New())
	require.ErrorIs(t, err, ErrInvalidItem)
	_, err = item.BindShoppingList("2026-12-21", listID)
	require.ErrorIs(t, err, ErrInvalidItem)
	restored, err := RestoreItem(after)
	require.NoError(t, err)
	require.Equal(t, after, restored.Data())
}

func TestLegacyShoppingRouteUsesExplicitList(t *testing.T) {
	listID := uuid.New()
	data := ItemData{
		ShoppingListID: listID,
	}
	require.Equal(t, listID.String(), data.EventShoppingListID())
	require.True(t, data.MatchesShoppingRoute("", listID))
	require.False(t, data.MatchesShoppingRoute("", uuid.Nil()))
	require.False(t, data.MatchesShoppingRoute(routeWeek, uuid.Nil()))
}
