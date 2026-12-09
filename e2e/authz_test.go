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

func TestAdminGrantsAndRevokesModuleAccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	admin := suite.Admin(ctx, t)
	user := suite.CreateUser(ctx, t, "SilverName")
	c := suite.HTTP(ctx, t)

	c.Expect(
		ctx,
		t,
		helpers.User{},
		http.MethodGet,
		helpers.ProductPath,
		nil,
		http.StatusUnauthorized,
	)
	c.Expect(ctx, t, user, http.MethodGet, helpers.ProductPath, nil, http.StatusForbidden)
	c.Expect(ctx, t, admin, http.MethodGet, helpers.ProductPath, nil, http.StatusOK)

	adminBootstrap := helpers.GetJSON[helpers.BootstrapView](
		ctx,
		t,
		c,
		admin,
		helpers.BootstrapPath,
	)
	require.True(t, adminBootstrap.Superuser)
	require.Equal(t, admin.ID, adminBootstrap.UserID)
	grant := map[string]string{
		"target_user_id": user.ID,
		"module_key":     "inventory",
	}
	c.Expect(ctx, t, user, http.MethodPost, helpers.GrantPath, grant, http.StatusForbidden)
	c.Expect(ctx, t, admin, http.MethodPost, helpers.GrantPath, grant, http.StatusNoContent)
	c.Expect(ctx, t, admin, http.MethodPost, helpers.GrantPath, grant, http.StatusNoContent)
	view := helpers.GetJSON[helpers.BootstrapView](ctx, t, c, user, helpers.BootstrapPath)
	require.False(t, view.Superuser)
	require.Equal(t, user.ID, view.UserID)
	require.Equal(t, []string{"inventory"}, view.Modules)
	c.Expect(ctx, t, user, http.MethodGet, helpers.ProductPath, nil, http.StatusOK)
	c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		helpers.ProductPath,
		map[string]string{
			"name": "Forbidden product",
			"unit": "g",
		},
		http.StatusForbidden,
	)
	path := helpers.GrantPath + "/" + user.ID + "/inventory"
	c.Expect(ctx, t, user, http.MethodDelete, path, nil, http.StatusForbidden)
	c.Expect(ctx, t, admin, http.MethodDelete, path, nil, http.StatusNoContent)
	c.Expect(ctx, t, admin, http.MethodDelete, path, nil, http.StatusNoContent)
	c.Expect(ctx, t, user, http.MethodGet, helpers.ProductPath, nil, http.StatusForbidden)
	view = helpers.GetJSON[helpers.BootstrapView](ctx, t, c, user, helpers.BootstrapPath)
	require.Empty(t, view.Modules)
	profilePath := "/bff/api/public/v1/profile"
	c.Expect(ctx, t, helpers.User{}, http.MethodGet, profilePath, nil, 401)
	profile := helpers.GetJSON[struct {
		UserID    string
		FirstName string
		Login     string
		Email     string
	}](
		ctx,
		t,
		c,
		user,
		profilePath,
	)
	require.Equal(t, user.ID, profile.UserID)
	require.Equal(t, "SilverName", profile.FirstName)
	require.NotEmpty(t, profile.Login)
	require.NotEmpty(t, profile.Email)
}
