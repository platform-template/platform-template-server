package public

import (
	"testing"
	"uuid"

	"github.com/distributed-programming-2026/lib/nutrition"
	"github.com/stretchr/testify/require"

	publicapi "recipes/api/server/publicapi"
	"recipes/internal/recipes/domain"
)

func TestRecipeInputNumericBounds(t *testing.T) {
	input := publicapi.RecipeInput{
		Servings:    nutrition.MaxServings,
		Ingredients: []publicapi.IngredientInput{{ProductId: uuid.New().String(), Quantity: nutrition.MaxQuantity}},
	}
	_, err := recipeInput(&input)
	require.NoError(t, err)
	input.Servings++
	_, err = recipeInput(&input)
	require.ErrorIs(t, err, domain.ErrInvalidRecipe)
	input.Servings--
	input.Ingredients[0].Quantity++
	_, err = recipeInput(&input)
	require.ErrorIs(t, err, domain.ErrInvalidRecipe)
}

func TestScaledIngredientOutputPreservesSafeLegacyValues(t *testing.T) {
	ingredient := domain.Ingredient{ProductID: uuid.New(), Quantity: nutrition.MaxPublicInteger}
	result, err := ingredientsOutput([]domain.Ingredient{ingredient})
	require.NoError(t, err)
	require.Equal(t, ingredient.Quantity, result[0].Quantity)
	ingredient.Quantity++
	_, err = ingredientsOutput([]domain.Ingredient{ingredient})
	require.ErrorIs(t, err, nutrition.ErrUnsafePublicNumber)
}
