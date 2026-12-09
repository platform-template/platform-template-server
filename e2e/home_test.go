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

func TestHomeCoreData(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	user := suite.CreateUser(ctx, t, "SilverName")

	c.Expect(ctx, t, helpers.User{}, http.MethodGet, helpers.HomePath, nil, http.StatusUnauthorized)

	data := c.Expect(ctx, t, user, http.MethodGet, helpers.HomePath, nil, http.StatusOK)
	fields := helpers.DecodeJSON[map[string]any](t, data)
	require.Len(t, fields, 4)
	require.Contains(t, fields, "bootstrap")
	require.Contains(t, fields, "profile")
	require.Contains(t, fields, "unreadCount")
	require.Contains(t, fields, "unavailableSections")
	initial := helpers.DecodeJSON[helpers.HomeView](t, data)
	require.Equal(t, user.ID, initial.Bootstrap.UserID)
	require.True(t, initial.Bootstrap.Authenticated)
	require.False(t, initial.Bootstrap.Superuser)
	require.Equal(t, []string{}, initial.Bootstrap.Modules)
	require.Equal(t, user.ID, initial.Profile.UserID)
	require.Equal(t, "SilverName", initial.Profile.FirstName)
	require.NotEmpty(t, initial.Profile.Login)
	require.NotEmpty(t, initial.Profile.Email)
	require.Zero(t, initial.UnreadCount)
	require.Equal(t, []string{}, initial.UnavailableSections)
	c.Expect(
		ctx,
		t,
		helpers.User{},
		http.MethodGet,
		helpers.BootstrapPath,
		nil,
		http.StatusUnauthorized,
	)

	c.GrantModules(ctx, t, admin, user, "inventory", "shopping")
	data = c.Expect(ctx, t, user, http.MethodGet, helpers.HomePath, nil, http.StatusOK)
	fields = helpers.DecodeJSON[map[string]any](t, data)
	require.Len(t, fields, 4)
	require.Contains(t, fields, "bootstrap")
	require.Contains(t, fields, "profile")
	require.Contains(t, fields, "unreadCount")
	require.Contains(t, fields, "unavailableSections")
	granted := helpers.DecodeJSON[helpers.HomeView](t, data)
	require.Equal(t, []string{"inventory", "shopping"}, granted.Bootstrap.Modules)
	require.Equal(t, initial.Profile, granted.Profile)
	bootstrap := helpers.GetJSON[helpers.BootstrapView](ctx, t, c, user, helpers.BootstrapPath)
	require.Equal(t, granted.Bootstrap, bootstrap)
	require.Empty(t, granted.UnavailableSections)

	c.Expect(
		ctx,
		t,
		admin,
		http.MethodDelete,
		helpers.GrantPath+"/"+user.ID+"/inventory",
		nil,
		http.StatusNoContent,
	)
	revoked := helpers.GetJSON[helpers.HomeView](ctx, t, c, user, helpers.HomePath)
	require.Equal(t, []string{"shopping"}, revoked.Bootstrap.Modules)
	require.Equal(t, initial.Profile, revoked.Profile)
	bootstrap = helpers.GetJSON[helpers.BootstrapView](ctx, t, c, user, helpers.BootstrapPath)
	require.Equal(t, revoked.Bootstrap, bootstrap)

	adminHome := helpers.GetJSON[helpers.HomeView](ctx, t, c, admin, helpers.HomePath)
	require.True(t, adminHome.Bootstrap.Superuser)
	require.True(t, adminHome.Bootstrap.Authenticated)
	require.Equal(t, admin.ID, adminHome.Bootstrap.UserID)
	require.Equal(t, admin.ID, adminHome.Profile.UserID)
	bootstrap = helpers.GetJSON[helpers.BootstrapView](ctx, t, c, admin, helpers.BootstrapPath)
	require.Equal(t, adminHome.Bootstrap, bootstrap)
}
