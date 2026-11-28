package domain

import (
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"
)

func TestReplacementWaitsForBothCompensations(t *testing.T) {
	data := ItemData{
		ID: uuid.New(), PlanID: uuid.New(), Kind: Product, ScheduledAt: time.Now(),
		Ingredients:  []Ingredient{{ProductID: uuid.New(), Quantity: 1000}},
		InventoryIDs: []uuid.UUID{uuid.New()}, ShoppingListID: uuid.New(), Revision: uuid.New(),
	}
	item, err := NewItem(data)
	require.NoError(t, err)
	changed, err := item.ApplyReservation(
		data.Revision,
		1,
		[]Ingredient{{ProductID: data.Ingredients[0].ProductID, Quantity: 400}},
	)
	require.NoError(t, err)
	require.True(t, changed)
	nextData := item.Data()
	nextData.Revision = uuid.New()
	nextData.Ingredients[0].Quantity = 500
	nextData.InventoryIDs = []uuid.UUID{uuid.New()}
	next, err := NewItem(nextData)
	require.NoError(t, err)
	actor := uuid.New()
	changed, err = item.RequestReplacement(actor, next)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, data.Revision, item.Data().Revision)
	item, err = RestoreItem(item.Data())
	require.NoError(t, err)
	changed, err = item.RequestReplacement(actor, next)
	require.NoError(t, err)
	require.False(t, changed)
	changed, err = item.ConfirmCancellation(data.Revision, ShoppingParticipant)
	require.NoError(t, err)
	require.True(t, changed)
	require.False(t, item.RestartAfterCancellation(uuid.New()))
	item, err = RestoreItem(item.Data())
	require.NoError(t, err)
	changed, err = item.ConfirmCancellation(data.Revision, InventoryParticipant)
	require.NoError(t, err)
	require.True(t, changed)
	require.True(t, item.RestartAfterCancellation(uuid.New()))
	require.Equal(t, nextData.Revision, item.Data().Revision)
	require.Equal(t, data.ID, item.Data().ID)
	require.Equal(t, Planning, item.Data().State)
	require.Equal(t, nextData.Ingredients, item.Data().Ingredients)
	require.Equal(t, nextData.InventoryIDs, item.Data().InventoryIDs)
	require.Nil(t, item.Data().PendingReplacement)
	changed, err = item.ApplyReservation(data.Revision, 99, nil)
	require.NoError(t, err)
	require.False(t, changed)
}
