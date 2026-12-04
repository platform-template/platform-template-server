package public

import (
	"testing"
	"time"
	"uuid"

	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"
	"github.com/stretchr/testify/require"

	"mealplanner/internal/mealplanner/domain"
)

func TestMealOutputRejectsUnsafeNumbers(t *testing.T) {
	data := domain.ItemData{
		ID: uuid.New(), PlanID: uuid.New(), Kind: domain.Product, ScheduledAt: time.Now(),
		ShoppingListID: uuid.New(), Revision: uuid.New(), InventoryIDs: []uuid.UUID{uuid.New()},
		Ingredients: []domain.Ingredient{{ProductID: uuid.New(), Quantity: jsonnumber.MaxSafeInteger}},
	}
	item, err := domain.NewItem(data)
	require.NoError(t, err)
	output, err := mealItemOutput(item)
	require.NoError(t, err)
	require.Equal(t, jsonnumber.MaxSafeInteger, output.Ingredients[0].Quantity)
	data.Ingredients[0].Quantity++
	item, err = domain.NewItem(data)
	require.NoError(t, err)
	_, err = mealItemOutput(item)
	require.ErrorIs(t, err, jsonnumber.ErrUnsafeInteger)
	data.Ingredients[0].Quantity = 1
	data.State = domain.Missing
	data.Shortages = data.Ingredients
	data.ReservationVersion = uint64(jsonnumber.MaxSafeInteger) + 1
	item, err = domain.RestoreItem(data)
	require.NoError(t, err)
	_, err = mealItemOutput(item)
	require.ErrorIs(t, err, jsonnumber.ErrUnsafeInteger)
}
