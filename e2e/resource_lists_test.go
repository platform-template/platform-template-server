//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestResourceListsBeyondHomePreview(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Owner")
	member := createSystemUser(ctx, t, "Member")
	c.grantModules(ctx, t, admin, owner, "inventory", "mealplanner", "shopping", "access")
	c.grantModules(ctx, t, admin, member, "inventory", "mealplanner", "shopping")
	type resource struct {
		ID   string
		Name string
		Role string
	}
	for _, tc := range []struct {
		path, kind, key, module, navigation string
	}{
		{inventoriesPath, "inventory", "inventories", "inventory", "/inventory"},
		{plansPath, "meal_plan", "plans", "mealplanner", "/meal-planner"},
		{shoppingListsPath, "shopping_list", "lists", "shopping", "/shopping"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var owned, shared []resource
			for i := range 23 {
				name := fmt.Sprintf("Resource %02d", i)
				id := c.createResource(ctx, t, owner, tc.path, map[string]string{"name": name})
				owned = append(owned, resource{ID: id, Name: name, Role: "owner"})
				if i == 22 {
					continue
				}
				role := "viewer"
				if i%2 == 0 {
					role = "editor"
				}
				c.share(ctx, t, owner, member, tc.kind, id, role)
				shared = append(shared, resource{ID: id, Name: name, Role: role})
			}
			get := func(user systemUser) []resource {
				t.Helper()
				return decodeJSON[map[string][]resource](t,
					c.expect(ctx, t, user, http.MethodGet, tc.path, nil, 200))[tc.key]
			}
			require.ElementsMatch(t, owned, get(owner))
			actual := get(member)
			require.ElementsMatch(t, shared, actual)
			require.NotContains(t, get(admin), owned[22])
			home := decodeJSON[homeView](t, c.expect(ctx, t, member, http.MethodGet, homePath, nil, 200))
			var preview []resource
			for _, item := range home.Resources {
				if item.Module == tc.module {
					preview = append(preview, resource{ID: item.ID, Name: item.Name, Role: item.Role})
				}
			}
			require.Len(t, preview, 20)
			require.ElementsMatch(t, actual[:20], preview)
			found := false
			for _, nav := range home.Navigation {
				if nav.ID == tc.module && nav.Path == tc.navigation {
					found = true
				}
			}
			require.True(t, found, "missing navigation for %s", tc.module)
			outside := actual[21]
			c.expect(ctx, t, member, http.MethodGet, tc.path+"/"+outside.ID, nil, 200)
			memberPath := accessPath + "/" + tc.kind + "/" + outside.ID + "/members/" + member.id
			c.expect(ctx, t, owner, http.MethodDelete, memberPath, nil, 204)
			var remaining []resource
			for _, item := range shared {
				if item.ID != outside.ID {
					remaining = append(remaining, item)
				}
			}
			require.ElementsMatch(t, remaining, get(member))
			require.ElementsMatch(t, owned, get(owner))
		})
	}
}
