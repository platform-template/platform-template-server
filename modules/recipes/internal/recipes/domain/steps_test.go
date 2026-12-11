package domain

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

const (
	stepBoil    = "Boil"
	stepServe   = "Serve"
	stepChanged = "changed"
)

func recipeWithSteps(t *testing.T, instructions string, steps []string) *Recipe {
	t.Helper()
	recipe, err := NewRecipe(RecipeData{
		ID:           uuid.New(),
		Name:         "Recipe",
		Servings:     2,
		Instructions: instructions,
		Steps:        steps,
		Ingredients: []Ingredient{
			{
				ProductID: uuid.New(),
				Quantity:  10,
			},
		},
	})
	require.NoError(t, err)
	return recipe
}

func TestRecipeLegacyInstructionsRemainIntact(t *testing.T) {
	const instructions = "Boil the water.\n\nAdd rice."
	recipe := recipeWithSteps(t, instructions, nil)

	require.Nil(t, recipe.Data().Steps)
	require.Equal(t, instructions, recipe.Data().Instructions)
	require.Equal(t, []string{instructions}, recipe.PreparationSteps())
}

func TestRecipeStepsRetainOrderAndAreIsolated(t *testing.T) {
	steps := []string{"Boil\nwater", "Add rice", stepServe}
	recipe := recipeWithSteps(t, "ignored", steps)
	steps[0] = stepChanged
	recipe.Data().Steps[1] = stepChanged
	recipe.PreparationSteps()[2] = stepChanged

	require.Equal(t, []string{"Boil\nwater", "Add rice", stepServe}, recipe.PreparationSteps())
	require.Equal(t, "Boil\nwater\n\nAdd rice\n\nServe", recipe.Data().Instructions)
}

func TestRecipeLegacyRevisionKeepsUnchangedStepBoundaries(t *testing.T) {
	recipe := recipeWithSteps(t, "", []string{stepBoil, stepServe})
	data := recipe.Data()
	data.Steps = nil
	data.Name = "Edited"

	require.NoError(t, recipe.ReviseData(data))

	require.Equal(t, []string{stepBoil, stepServe}, recipe.PreparationSteps())
	require.Equal(t, "Edited", recipe.Data().Name)
}

func TestRecipeLegacyRevisionCanChangeInstructions(t *testing.T) {
	recipe := recipeWithSteps(t, "", []string{stepBoil, stepServe})
	data := recipe.Data()
	data.Steps = nil
	data.Instructions = "Different instructions"

	require.NoError(t, recipe.ReviseData(data))

	require.Nil(t, recipe.Data().Steps)
	require.Equal(t, []string{"Different instructions"}, recipe.PreparationSteps())
}

func TestRecipeExplicitEmptyStepsClearInstructions(t *testing.T) {
	recipe := recipeWithSteps(t, "", []string{stepBoil, stepServe})
	data := recipe.Data()
	data.Steps = []string{}

	require.NoError(t, recipe.ReviseData(data))

	require.NotNil(t, recipe.Data().Steps)
	require.Empty(t, recipe.PreparationSteps())
	require.Empty(t, recipe.Data().Instructions)
}

func TestRecipeRejectsBlankPreparationSteps(t *testing.T) {
	recipe := recipeWithSteps(t, "", []string{stepBoil})
	data := recipe.Data()
	data.Steps = []string{stepServe, " \n "}

	require.ErrorIs(t, recipe.ReviseData(data), ErrInvalidRecipe)
	require.Equal(t, []string{stepBoil}, recipe.PreparationSteps())
}
