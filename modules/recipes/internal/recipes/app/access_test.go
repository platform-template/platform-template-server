package app

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"

	"recipes/internal/recipes/domain"
	"recipes/internal/recipes/infra/mysql"
)

type failingUnit struct {
	uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	err error
}

func (u failingUnit) ExecuteWithRepositoryProvider(_ context.Context, _ func(*mysql.RepositoryProvider) error) error {
	return u.err
}

type catalogStub struct{}

func (catalogStub) ValidateProduct(context.Context, uuid.UUID) error { return nil }

func TestCreateRecipeReturnsPersistenceError(t *testing.T) {
	persistenceErr := errors.New("persistence failed")
	service := NewService(failingUnit{err: persistenceErr}, nil, catalogStub{})

	_, err := service.CreateRecipe(t.Context(), uuid.New(), domain.RecipeData{
		Name: "Рис для соло-керри", Servings: 1, Ingredients: []domain.Ingredient{{ProductID: uuid.New(), Quantity: 1}},
	})

	require.ErrorIs(t, err, persistenceErr)
}

func TestGetRecipeReturnsPersistenceError(t *testing.T) {
	expected := errors.New("transaction failed")
	service := NewService(failingUnit{err: expected}, nil, catalogStub{})
	_, err := service.GetRecipe(t.Context(), uuid.New(), uuid.New())
	require.ErrorIs(t, err, expected)
}
