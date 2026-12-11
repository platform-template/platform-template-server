package mysql_tests

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	publicapi "recipes/api/server/publicapi"
	public "recipes/internal/recipes/infra/handlers/public"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

func TestRecipeStepsHTTP(t *testing.T) {
	_, _, unit := newRecipeDatabase(t)
	first, second := uuid.New(), uuid.New()
	service := newRecipeService(t, unit, first, second)
	owner := uuid.New()
	register, err := public.Register(service, slog.Default())
	require.NoError(t, err)
	router := chi.NewRouter()
	require.NoError(t, register(router))
	request := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var payload []byte
		if body != nil {
			var err error
			payload, err = json.Marshal(body)
			require.NoError(t, err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(payload))
		req.Header.Set("X-Auth-User", owner.String())
		req.Header.Set("Content-Type", "application/json")
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		return result
	}

	const base = "/api/public/v1/recipes"
	const legacy = "Wash vegetables.\n\nCut them."
	body := publicapi.RecipeInput{
		Name:         "Steps fixture",
		Description:  "Description",
		Instructions: legacy,
		Servings:     2,
		Ingredients: []publicapi.IngredientInput{
			{
				ProductId: first.String(),
				Quantity:  100,
			},
		},
	}
	created := request(http.MethodPost, base, body)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var recipe publicapi.Recipe
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &recipe))
	require.NotNil(t, recipe.Steps)
	require.Equal(t, []string{legacy}, *recipe.Steps)
	require.Equal(t, legacy, recipe.Instructions)
	path := base + "/" + recipe.Id

	steps := []string{"Сварить яйца\nВкрутую", "Нарезать овощи", "Подать"}
	body.Steps = &steps
	body.Instructions = "This field is superseded by steps"
	body.Ingredients = []publicapi.IngredientInput{
		{
			ProductId: second.String(),
			Quantity:  25,
		},
	}
	revised := request(http.MethodPut, path, body)
	require.Equal(t, http.StatusNoContent, revised.Code, revised.Body.String())

	loaded := request(http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, loaded.Code, loaded.Body.String())
	require.NoError(t, json.Unmarshal(loaded.Body.Bytes(), &recipe))
	require.NotNil(t, recipe.Steps)
	require.Equal(t, steps, *recipe.Steps)
	require.Equal(t, "Сварить яйца\nВкрутую\n\nНарезать овощи\n\nПодать", recipe.Instructions)
	require.Len(t, recipe.Ingredients, 1)
	require.Equal(t, second.String(), recipe.Ingredients[0].ProductId)
	require.EqualValues(t, 25, recipe.Ingredients[0].Quantity)

	list := request(http.MethodGet, base, nil)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	var page struct {
		Recipes []publicapi.Recipe `json:"recipes"`
	}
	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &page))
	require.Len(t, page.Recipes, 1)
	require.NotNil(t, page.Recipes[0].Steps)
	require.Equal(t, steps, *page.Recipes[0].Steps)

	// A client that only understands instructions can still revise other fields.
	body.Steps = nil
	body.Instructions = recipe.Instructions
	body.Name = "Edited by old client"
	revised = request(http.MethodPut, path, body)
	require.Equal(t, http.StatusNoContent, revised.Code, revised.Body.String())
	loaded = request(http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, loaded.Code, loaded.Body.String())
	require.NoError(t, json.Unmarshal(loaded.Body.Bytes(), &recipe))
	require.NotNil(t, recipe.Steps)
	require.Equal(t, steps, *recipe.Steps)
	require.Equal(t, body.Name, recipe.Name)

	blank := []string{" "}
	body.Steps = &blank
	require.Equal(t, http.StatusBadRequest, request(http.MethodPut, path, body).Code)

	empty := []string{}
	body.Steps = &empty
	revised = request(http.MethodPut, path, body)
	require.Equal(t, http.StatusNoContent, revised.Code, revised.Body.String())
	loaded = request(http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, loaded.Code, loaded.Body.String())
	require.NoError(t, json.Unmarshal(loaded.Body.Bytes(), &recipe))
	require.NotNil(t, recipe.Steps)
	require.Empty(t, *recipe.Steps)
	require.Empty(t, recipe.Instructions)
}
