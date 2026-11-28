//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	productPath   = "/inventory/api/public/v1/products"
	bootstrapPath = "/bff/api/public/v1/bootstrap"
	grantPath     = "/api/v1/authz/grants"
)

type bootstrapView struct {
	UserID        string
	Authenticated bool
	Modules       []string
	Superuser     bool
}

func TestAuthzGateway(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	admin := adminUser(ctx, t)
	user := createSystemUser(ctx, t, "SilverName")
	c := newSystemHTTP(ctx, t)

	c.expect(ctx, t, systemUser{}, http.MethodGet, productPath, nil, http.StatusUnauthorized)
	c.expect(ctx, t, user, http.MethodGet, productPath, nil, http.StatusForbidden)
	c.expect(ctx, t, admin, http.MethodGet, productPath, nil, http.StatusOK)
	// External identity headers cannot substitute for a session.
	code, _, err := c.call(ctx, systemUser{}, http.MethodGet, productPath, nil,
		http.Header{"X-Auth-User": []string{admin.id}})
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, code)

	adminBootstrap := decodeJSON[bootstrapView](t, c.expect(ctx, t, admin, http.MethodGet, bootstrapPath, nil, 200))
	require.True(t, adminBootstrap.Superuser)
	require.Equal(t, admin.id, adminBootstrap.UserID)
	grant := map[string]string{"target_user_id": user.id, "module_key": "inventory"}
	c.expect(ctx, t, user, http.MethodPost, grantPath, grant, http.StatusForbidden)
	c.expect(ctx, t, admin, http.MethodPost, grantPath, grant, http.StatusNoContent)
	c.expect(ctx, t, admin, http.MethodPost, grantPath, grant, http.StatusNoContent)
	view := decodeJSON[bootstrapView](t, c.expect(ctx, t, user, http.MethodGet, bootstrapPath, nil, 200))
	require.False(t, view.Superuser)
	require.Equal(t, user.id, view.UserID)
	require.Equal(t, []string{"inventory"}, view.Modules)
	c.expect(ctx, t, user, http.MethodGet, productPath, nil, http.StatusOK)
	c.expect(ctx, t, user, http.MethodPost, productPath,
		map[string]string{"name": "Forbidden product", "unit": "g"}, http.StatusForbidden)
	path := grantPath + "/" + user.id + "/inventory"
	c.expect(ctx, t, user, http.MethodDelete, path, nil, http.StatusForbidden)
	c.expect(ctx, t, admin, http.MethodDelete, path, nil, http.StatusNoContent)
	c.expect(ctx, t, admin, http.MethodDelete, path, nil, http.StatusNoContent)
	c.expect(ctx, t, user, http.MethodGet, productPath, nil, http.StatusForbidden)
	view = decodeJSON[bootstrapView](t, c.expect(ctx, t, user, http.MethodGet, bootstrapPath, nil, 200))
	require.Empty(t, view.Modules)
	profilePath := "/bff/api/public/v1/profile"
	c.expect(ctx, t, systemUser{}, http.MethodGet, profilePath, nil, 401)
	profile := decodeJSON[struct {
		UserID    string
		FirstName string
		Login     string
		Email     string
	}](t, c.expect(ctx, t, user, http.MethodGet, profilePath, nil, 200))
	require.Equal(t, user.id, profile.UserID)
	require.Equal(t, "SilverName", profile.FirstName)
	require.NotEmpty(t, profile.Login)
	require.NotEmpty(t, profile.Email)

	for _, dependency := range []string{"session-service", "authz-service"} {
		t.Run(dependency+" unavailable", func(t *testing.T) {
			require.NoError(t, env.StopService(ctx, dependency))
			t.Cleanup(func() { _ = env.StartService(context.Background(), dependency) })
			code, _, err := c.call(ctx, admin, http.MethodGet, productPath, nil, nil)
			require.NoError(t, err)
			require.NotEqual(t, http.StatusOK, code)
			require.NoError(t, env.StartService(ctx, dependency))
			c.waitJSON(ctx, t, admin, productPath, func(_ *assert.CollectT, _ []byte) {})
		})
	}
}
