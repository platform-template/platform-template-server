//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"e2e/internal/helpers"
)

func TestManageRecipe(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	user := suite.CreateUser(ctx, t, "Recipe author")
	c.GrantModules(ctx, t, admin, user, "inventory", "recipes")
	product := c.CreateProduct(ctx, t, admin, "Rice")

	type ingredient struct {
		ProductID string `json:"productId"`
		Quantity  int64  `json:"quantity"`
	}
	type recipeInput struct {
		Name         string       `json:"name"`
		Description  string       `json:"description"`
		Instructions string       `json:"instructions"`
		Servings     int64        `json:"servings"`
		Ingredients  []ingredient `json:"ingredients"`
	}
	type recipeView struct {
		ID string
		recipeInput
	}

	input := recipeInput{
		Name:         "Rice",
		Description:  "Simple dinner",
		Instructions: "Boil rice",
		Servings:     2,
		Ingredients: []ingredient{
			{
				ProductID: product,
				Quantity:  200,
			},
		},
	}
	createdData := c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		helpers.RecipesPath,
		input,
		http.StatusCreated,
	)
	created := helpers.DecodeJSON[recipeView](t, createdData)
	require.NotEmpty(t, created.ID)
	require.Equal(t, input, created.recipeInput)
	path := helpers.RecipesPath + "/" + created.ID
	require.Equal(t, created, helpers.GetJSON[recipeView](ctx, t, c, user, path))

	scaled := helpers.GetJSON[struct{ Ingredients []ingredient }](
		ctx,
		t,
		c,
		user,
		path+"/ingredients?servings=4",
	)
	require.Equal(
		t,
		[]ingredient{
			{
				ProductID: product,
				Quantity:  400,
			},
		},
		scaled.Ingredients,
	)

	input.Name = "Rice for four"
	input.Servings = 4
	input.Ingredients[0].Quantity = 500
	c.Expect(ctx, t, user, http.MethodPut, path, input, http.StatusNoContent)
	expected := recipeView{
		ID:          created.ID,
		recipeInput: input,
	}
	require.Equal(t, expected, helpers.GetJSON[recipeView](ctx, t, c, user, path))
	list := helpers.GetJSON[struct{ Recipes []recipeView }](ctx, t, c, user, helpers.RecipesPath)
	require.Equal(t, []recipeView{expected}, list.Recipes)

	c.Expect(ctx, t, user, http.MethodDelete, path, nil, http.StatusNoContent)
	c.Expect(ctx, t, user, http.MethodGet, path, nil, http.StatusNotFound)
	list = helpers.GetJSON[struct{ Recipes []recipeView }](ctx, t, c, user, helpers.RecipesPath)
	require.Empty(t, list.Recipes)
}

func TestShareRecipe(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	owner := suite.CreateUser(ctx, t, "Owner")
	member := suite.CreateUser(ctx, t, "Member")

	c.GrantModules(ctx, t, admin, owner, "inventory", "recipes")
	c.GrantModules(ctx, t, admin, member, "inventory", "recipes")
	product := c.CreateProduct(ctx, t, admin, "Rice")
	input := map[string]any{
		"name":         "Rice",
		"description":  "",
		"instructions": "Cook",
		"servings":     1,
		"ingredients": []map[string]any{
			{
				"productId": product,
				"quantity":  100,
			},
		},
	}
	id := c.CreateResource(ctx, t, owner, helpers.RecipesPath, input)
	input["name"] = "Shared rice"
	path := helpers.RecipesPath + "/" + id
	membersPath := path + "/members"
	memberPath := membersPath + "/" + member.ID

	c.Expect(ctx, t, member, http.MethodGet, path, nil, http.StatusNotFound)
	c.Expect(ctx, t, admin, http.MethodGet, path, nil, http.StatusNotFound)
	list := helpers.GetJSON[helpers.RecipeListView](ctx, t, c, member, helpers.RecipesPath)
	require.Equal(t, []helpers.ResourceView{}, list.Recipes)

	c.Expect(
		ctx,
		t,
		owner,
		http.MethodPost,
		membersPath,
		map[string]string{
			"userId": member.ID,
			"role":   "viewer",
		},
		http.StatusNoContent,
	)
	c.Expect(ctx, t, member, http.MethodGet, path, nil, http.StatusOK)
	list = helpers.GetJSON[helpers.RecipeListView](ctx, t, c, member, helpers.RecipesPath)
	require.Equal(t, []helpers.ResourceView{
		{
			ID:   id,
			Name: "Rice",
			Role: "viewer",
		},
	}, list.Recipes)
	c.Expect(ctx, t, member, http.MethodPut, path, input, http.StatusNotFound)
	require.Equal(
		t,
		"Rice",
		helpers.GetJSON[helpers.ResourceView](ctx, t, c, owner, path).Name,
	)

	role := map[string]string{"role": "editor"}
	c.Expect(ctx, t, member, http.MethodPut, memberPath, role, http.StatusForbidden)
	c.Expect(ctx, t, owner, http.MethodPut, memberPath, role, http.StatusNoContent)
	c.Expect(ctx, t, member, http.MethodPut, path, input, http.StatusNoContent)
	require.Equal(
		t,
		"Shared rice",
		helpers.GetJSON[helpers.ResourceView](ctx, t, c, owner, path).Name,
	)
	list = helpers.GetJSON[helpers.RecipeListView](ctx, t, c, member, helpers.RecipesPath)
	require.Equal(t, []helpers.ResourceView{
		{
			ID:   id,
			Name: "Shared rice",
			Role: "editor",
		},
	}, list.Recipes)

	c.Expect(ctx, t, owner, http.MethodDelete, memberPath, nil, http.StatusNoContent)
	c.Expect(ctx, t, member, http.MethodGet, path, nil, http.StatusNotFound)
	input["name"] = "Forbidden rename"
	c.Expect(ctx, t, member, http.MethodPut, path, input, http.StatusNotFound)
	list = helpers.GetJSON[helpers.RecipeListView](ctx, t, c, member, helpers.RecipesPath)
	require.Equal(t, []helpers.ResourceView{}, list.Recipes)
	require.Equal(
		t,
		"Shared rice",
		helpers.GetJSON[helpers.ResourceView](ctx, t, c, owner, path).Name,
	)
}
