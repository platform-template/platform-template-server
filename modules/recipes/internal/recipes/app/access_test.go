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

type ownerRegistrarStub struct {
	err      error
	recipeID uuid.UUID
	ownerID  uuid.UUID
}

type recipeAccessStub struct {
	allowed bool
	err     error
}

func (s recipeAccessStub) CanViewRecipe(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return s.allowed, s.err
}

func (s recipeAccessStub) CanEditRecipe(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return s.allowed, s.err
}

func (recipeAccessStub) ListRecipes(context.Context, uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

func (r *ownerRegistrarStub) RegisterOwner(_ context.Context, recipeID, ownerID uuid.UUID) error {
	r.recipeID, r.ownerID = recipeID, ownerID
	return r.err
}

func TestCreateRecipeRegistersAccessOwnerBeforePersistence(t *testing.T) {
	persistenceErr := errors.New("persistence failed")
	registrar := &ownerRegistrarStub{}
	service := NewAccessRegisteringService(
		NewService(failingUnit{err: persistenceErr}, nil, catalogStub{}),
		registrar,
	)
	ownerID := uuid.New()

	_, err := service.CreateRecipe(t.Context(), ownerID, domain.RecipeData{
		Name: "Soup", Servings: 1, Ingredients: []domain.Ingredient{{ProductID: uuid.New(), Quantity: 1}},
	})

	require.ErrorIs(t, err, persistenceErr)
	require.NotEqual(t, uuid.Nil(), registrar.recipeID)
	require.Equal(t, ownerID, registrar.ownerID)
}

func TestCreateRecipeStopsWhenAccessRegistrationFails(t *testing.T) {
	registrationErr := errors.New("access unavailable")
	service := NewAccessRegisteringService(
		NewService(failingUnit{}, nil, catalogStub{}),
		&ownerRegistrarStub{err: registrationErr},
	)

	_, err := service.CreateRecipe(t.Context(), uuid.New(), domain.RecipeData{
		Name: "Soup", Servings: 1, Ingredients: []domain.Ingredient{{ProductID: uuid.New(), Quantity: 1}},
	})

	require.ErrorIs(t, err, registrationErr)
}

func TestGetRecipeRejectsUserWithoutAccessBeforePersistence(t *testing.T) {
	service := NewAccessCheckingService(NewService(failingUnit{}, nil, catalogStub{}), recipeAccessStub{})

	_, err := service.GetRecipe(t.Context(), uuid.New(), uuid.New())

	require.ErrorIs(t, err, domain.ErrRecipeNotFound)
}
