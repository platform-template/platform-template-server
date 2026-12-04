package app

import (
	"testing"

	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"
	"github.com/stretchr/testify/require"

	"shopping/internal/shopping/domain"
)

func TestNewPurchaseCumulativeBounds(t *testing.T) {
	data := domain.DemandData{Required: 1, Purchased: jsonnumber.MaxSafeInteger - 1}
	require.True(t, validNewPurchase(data, 1))
	require.False(t, validNewPurchase(data, 2))
	data.Purchased = 0
	require.True(t, validNewPurchase(data, domain.MaxQuantity))
	require.False(t, validNewPurchase(data, domain.MaxQuantity+1))
	shortage := int64(2)
	data.Source = &domain.Source{}
	data.AllocationShortage = &shortage
	data.Purchased = jsonnumber.MaxSafeInteger - 3
	require.True(t, validNewPurchase(data, 1))
	require.False(t, validNewPurchase(data, 2))
	data.Cancelled = true
	require.True(t, validNewPurchase(data, 3))
}
