package mysql_tests

import (
	"inventory/internal/inventory/app"
	"testing"

	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"
	"github.com/stretchr/testify/require"

	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/mysql/repository"
)

func TestStockAdditionAtPublicLimit(t *testing.T) {
	svc := newService()
	ctx := t.Context()
	product, err := svc.CreateProduct(ctx, "numeric limit fixture", domain.UnitGrams)
	require.NoError(t, err)
	stock, err := domain.NewStock(testInventoryID, product.ID(), jsonnumber.MaxSafeInteger-1, 0)
	require.NoError(t, err)
	repo := repository.NewStockRepository(ctx, client)
	require.NoError(t, repo.Create(stock))
	require.NoError(t, svc.AddStock(app.WithTrustedInternal(ctx), testInventoryID, product.ID(), 1))
	require.ErrorIs(
		t,
		svc.AddStock(app.WithTrustedInternal(ctx), testInventoryID, product.ID(), 1),
		domain.ErrInvalidStock,
	)
	actual, err := repo.GetByProductID(testInventoryID, product.ID())
	require.NoError(t, err)
	require.Equal(t, jsonnumber.MaxSafeInteger, actual.Quantity)
}
