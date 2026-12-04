//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"e2e/internal/clients"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuxiliaryModuleGatewayAuthorization(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Access owner")
	member := createSystemUser(ctx, t, "Access member")
	c.grantModules(ctx, t, admin, owner, "inventory")
	c.grantModules(ctx, t, admin, member, "inventory", "audit")
	inventory := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Private inventory"})
	resources := inventoriesPath
	members := resources + "/" + inventory + "/members"

	for _, path := range []string{resources, members, notificationsPath, notificationsPath + "/unread-count", auditPath, auditPath + "/by-event-id?eventId=missing"} {
		code, _, err := c.call(ctx, systemUser{}, http.MethodGet, path, nil, http.Header{"X-Auth-User": {admin.id}})
		require.NoError(t, err)
		require.Equal(t, http.StatusUnauthorized, code, path)
	}
	// A global grant for Inventory or Audit cannot grant ownership or superuser rights.
	code, _, err := c.call(ctx, member, http.MethodGet, members, nil, http.Header{"X-Auth-User": {owner.id}})
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, code)
	for _, path := range []string{auditPath, auditPath + "/by-event-id?eventId=missing"} {
		code, _, err := c.call(ctx, member, http.MethodGet, path, nil, http.Header{"X-Auth-User": {admin.id}})
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, code, path)
	}
	c.expect(ctx, t, owner, http.MethodGet, members, nil, 200)
	c.expect(ctx, t, admin, http.MethodGet, auditPath, nil, 200)
	c.expect(ctx, t, admin, http.MethodGet, auditPath+"/by-event-id?eventId=missing", nil, 404)
	for _, origins := range [][]string{{"https://example.org"}, {c.address, "https://example.org"}} {
		code, _, err = c.call(ctx, owner, http.MethodGet, members, nil, http.Header{"Origin": origins})
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, code)
	}
	c.expect(ctx, t, member, http.MethodGet, notificationsPath, nil, 200)
	c.share(ctx, t, owner, member, "inventory", inventory, "viewer")
	c.expect(ctx, t, member, http.MethodGet, resources, nil, 200)

	// Session is required at the edge of all three modules. Authz is required
	// only for Inventory and Audit; Notifications must not acquire that dependency.
	for _, dependency := range []string{"session-service", "authz-service"} {
		t.Run(dependency+" unavailable", func(t *testing.T) {
			require.NoError(t, env.StopService(ctx, dependency))
			t.Cleanup(func() { _ = env.StartService(context.Background(), dependency) })
			for _, path := range []string{resources, auditPath, notificationsPath} {
				code, _, err := c.call(ctx, admin, http.MethodGet, path, nil, nil)
				require.NoError(t, err)
				if path == notificationsPath && dependency == "authz-service" {
					require.Equal(t, http.StatusOK, code)
				} else {
					require.GreaterOrEqual(t, code, 500, path)
				}
			}
			require.NoError(t, env.StartService(ctx, dependency))
			for _, path := range []string{resources, auditPath, notificationsPath} {
				c.waitJSON(ctx, t, admin, path, func(_ *assert.CollectT, _ []byte) {})
			}
		})
	}
	c.expect(ctx, t, admin, http.MethodDelete, grantPath+"/"+member.id+"/inventory", nil, 204)
	c.expect(ctx, t, member, http.MethodGet, resources, nil, 403)
	c.expect(ctx, t, member, http.MethodGet, members, nil, 403)
	c.expect(ctx, t, member, http.MethodGet, notificationsPath, nil, 200)
	c.grantModules(ctx, t, admin, member, "inventory")
	auth, err := clients.Auth(ctx, env)
	require.NoError(t, err)
	response, err := auth.LogoutWithResponse(ctx, withCookie(member.cookie))
	require.NoError(t, err)
	require.Equal(t, http.StatusNoContent, response.StatusCode())
	for _, path := range []string{resources, notificationsPath, auditPath} {
		c.expect(ctx, t, member, http.MethodGet, path, nil, 401)
	}
}
