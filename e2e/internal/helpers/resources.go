package helpers

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	ProductPath       = "/inventory/api/public/v1/products"
	GrantPath         = "/api/v1/authz/grants"
	InventoriesPath   = "/inventory/api/public/v1/inventories"
	RecipesPath       = "/recipes/api/public/v1/recipes"
	PlansPath         = "/mealplanner/api/public/v1/meal-plans"
	ShoppingListsPath = "/shopping/api/public/v1/shopping-lists"
)

func ResourcePath(kind string) string {
	switch kind {
	case "inventory":
		return InventoriesPath
	case "recipe":
		return RecipesPath
	case "meal_plan":
		return PlansPath
	case "shopping_list":
		return ShoppingListsPath
	default:
		panic("unknown resource type: " + kind)
	}
}

func (c HTTP) CreateResource(
	ctx context.Context,
	t *testing.T,
	owner User,
	path string,
	input any,
) string {
	t.Helper()
	id := DecodeJSON[Identifier](t, c.Expect(ctx, t, owner, http.MethodPost, path, input, 201)).ID
	require.NotEmpty(t, id)

	require.Equal(t, id, GetJSON[Identifier](ctx, t, c, owner, path+"/"+id).ID)
	return id
}

func (c HTTP) Share(
	ctx context.Context,
	t *testing.T,
	owner, member User,
	resourceType, id, role string,
) {
	t.Helper()
	c.Expect(
		ctx,
		t,
		owner,
		http.MethodPost,
		ResourcePath(resourceType)+"/"+id+"/members",
		map[string]string{
			"userId": member.ID,
			"role":   role,
		},
		http.StatusNoContent,
	)
}

func (c HTTP) GrantModules(ctx context.Context, t *testing.T, admin, user User, modules ...string) {
	t.Helper()
	for _, module := range modules {
		c.Expect(
			ctx,
			t,
			admin,
			http.MethodPost,
			GrantPath,
			map[string]string{
				"target_user_id": user.ID,
				"module_key":     module,
			},
			http.StatusNoContent,
		)
	}
}

func (c HTTP) CreateProduct(ctx context.Context, t *testing.T, admin User, name string) string {
	t.Helper()
	return DecodeJSON[Identifier](
		t,
		c.Expect(
			ctx,
			t,
			admin,
			http.MethodPost,
			ProductPath,
			map[string]string{
				"name": name + " " + uuid.NewString(),
				"unit": "g",
			},
			http.StatusCreated,
		),
	).ID
}

func (c HTTP) CreateStock(
	ctx context.Context,
	t *testing.T,
	owner User,
	path string,
	quantity int,
) {
	t.Helper()
	c.Expect(ctx, t, owner, http.MethodPost, path, nil, http.StatusCreated)
	c.Expect(
		ctx,
		t,
		owner,
		http.MethodPost,
		path+"/add",
		map[string]int{"quantity": quantity},
		http.StatusNoContent,
	)
}
