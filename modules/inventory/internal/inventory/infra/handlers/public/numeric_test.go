package public

import (
	"testing"
	"uuid"

	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"
	"github.com/stretchr/testify/require"

	"inventory/internal/inventory/domain"
)

func TestStockResponseSafeRange(t *testing.T) {
	stock, err := domain.NewStock(uuid.New(), uuid.New(), jsonnumber.MaxSafeInteger, 1)
	require.NoError(t, err)
	response, err := stockResponse(stock)
	require.NoError(t, err)
	require.Equal(t, jsonnumber.MaxSafeInteger, response.Quantity)
	require.Equal(t, jsonnumber.MaxSafeInteger-1, response.Available)
	stock, err = stock.Add(1)
	require.NoError(t, err)
	_, err = stockResponse(stock)
	require.ErrorIs(t, err, jsonnumber.ErrUnsafeInteger)
}
