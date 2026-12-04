package app

import (
	"testing"

	"github.com/distributed-programming-2026/lib/nutrition"
	"github.com/stretchr/testify/require"

	"shopping/internal/shopping/domain"
)

func TestNewPurchaseCumulativeBounds(t *testing.T) {
	data := domain.DemandData{Required: 1, Purchased: nutrition.MaxPublicInteger - 1}
	require.True(t, validNewPurchase(data, 1))
	require.False(t, validNewPurchase(data, 2))
	data.Purchased = 0
	require.True(t, validNewPurchase(data, nutrition.MaxQuantity))
	require.False(t, validNewPurchase(data, nutrition.MaxQuantity+1))
	shortage := int64(2)
	data.Source = &domain.Source{}
	data.AllocationShortage = &shortage
	data.Purchased = nutrition.MaxPublicInteger - 3
	require.True(t, validNewPurchase(data, 1))
	require.False(t, validNewPurchase(data, 2))
	data.Cancelled = true
	require.True(t, validNewPurchase(data, 3))
}
