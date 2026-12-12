package domain

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

func TestPlanSettingsValidation(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	for _, invalid := range [][]uuid.UUID{
		{first, first},
		{uuid.Nil()},
	} {
		_, err := NewPlanWithSettings(uuid.New(), "Week", invalid, "Europe/Vienna")
		require.ErrorIs(t, err, ErrInvalidPlan)
	}
	_, err := NewPlanWithSettings(uuid.New(), "Week", []uuid.UUID{}, "Europe/Vienna")
	require.ErrorIs(t, err, ErrInvalidPlan)
	for _, invalid := range []string{"", "Local", "Not/AZone", "+03:00"} {
		_, err := NewPlanWithSettings(uuid.New(), "Week", []uuid.UUID{first}, invalid)
		require.ErrorIs(t, err, ErrInvalidPlan)
	}
	ids := []uuid.UUID{first, second}
	plan, err := NewPlanWithSettings(uuid.New(), "Week", ids, "Europe/Vienna")
	require.NoError(t, err)
	ids[0] = uuid.New()
	got := plan.InventoryIDs()
	got[1] = uuid.New()
	require.Equal(t, []uuid.UUID{first, second}, plan.InventoryIDs())
	require.Equal(t, "Europe/Vienna", plan.TimeZone())
	require.NoError(t, plan.SetInventories(nil))
	require.Empty(t, plan.InventoryIDs())
	require.NoError(t, plan.SetInventories([]uuid.UUID{first, second}))
	require.Equal(t, []uuid.UUID{first, second}, plan.InventoryIDs())
}

func TestLegacyPlanDefaults(t *testing.T) {
	plan, err := NewPlan(uuid.New(), "Week")
	require.NoError(t, err)
	require.NotNil(t, plan.InventoryIDs())
	require.Empty(t, plan.InventoryIDs())
	require.Equal(t, "UTC", plan.TimeZone())
}
