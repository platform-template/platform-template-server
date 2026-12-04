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

const homePath = "/bff/api/public/v1/home"

type homeResourceView struct {
	Module string
	ID     string
	Name   string
	Role   string
}

type homeView struct {
	Bootstrap bootstrapView
	Profile   struct {
		UserID    string
		FirstName string
	}
	Navigation []struct {
		ID   string
		Path string
	}
	Resources           []homeResourceView
	UnreadCount         int64
	UnavailableSections []string
}

func TestHomeResourceAccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	owner := createSystemUser(ctx, t, "Papich")
	member := createSystemUser(ctx, t, "SilverName")
	getHome := func(user systemUser) homeView {
		t.Helper()
		home := decodeJSON[homeView](t, c.expect(ctx, t, user, http.MethodGet, homePath, nil, 200))
		require.Equal(t, user.id, home.Bootstrap.UserID)
		require.Equal(t, user.id, home.Profile.UserID)
		require.True(t, home.Bootstrap.Authenticated)
		require.NotNil(t, home.Navigation)
		require.NotNil(t, home.Resources)
		return home
	}
	c.expect(ctx, t, systemUser{}, http.MethodGet, homePath, nil, 401)
	code, _, err := c.call(ctx, systemUser{}, http.MethodGet, homePath, nil,
		http.Header{"X-Auth-User": {admin.id}})
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, code)
	initial := getHome(member)
	require.Equal(t, "SilverName", initial.Profile.FirstName)
	require.Empty(t, initial.Navigation)
	require.Empty(t, initial.Resources)
	require.Zero(t, initial.UnreadCount)

	c.grantModules(ctx, t, admin, owner, "inventory", "access")
	c.grantModules(ctx, t, admin, member, "inventory", "access")
	shared := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Общий холодос"})
	private := c.createResource(ctx, t, owner, inventoriesPath, map[string]string{"name": "Личный холодос"})
	require.NotEqual(t, private, shared)
	require.Empty(t, getHome(member).Resources)
	c.share(ctx, t, owner, member, "inventory", shared, "viewer")

	home := getHome(member)
	require.Len(t, home.Navigation, 1)
	require.Equal(t, "inventory", home.Navigation[0].ID)
	require.Equal(t, "/inventory", home.Navigation[0].Path)
	require.Equal(t, []homeResourceView{
		{Module: "inventory", ID: shared, Name: "Общий холодос", Role: "viewer"},
	}, home.Resources)
	code, data, err := c.call(ctx, member, http.MethodGet, homePath, nil,
		http.Header{"X-Auth-User": {owner.id, admin.id}})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, code)
	spoofed := decodeJSON[homeView](t, data)
	require.Equal(t, home.Bootstrap, spoofed.Bootstrap)
	require.Equal(t, home.Profile, spoofed.Profile)
	require.Equal(t, home.Navigation, spoofed.Navigation)
	require.Equal(t, home.Resources, spoofed.Resources)
	c.waitJSON(ctx, t, member, homePath, func(collected *assert.CollectT, data []byte) {
		require.EqualValues(collected, 1, decodeJSON[homeView](collected, data).UnreadCount)
	})
	notifications := decodeJSON[notificationList](t,
		c.expect(ctx, t, member, http.MethodGet, notificationsPath+"?unreadOnly=true", nil, 200))
	require.Len(t, notifications.Notifications, 1)
	require.Equal(t, "access.granted", notifications.Notifications[0].Kind)
	c.expect(ctx, t, member, http.MethodPatch,
		notificationsPath+"/"+notifications.Notifications[0].ID+"/read", nil, 204)
	require.Zero(t, getHome(member).UnreadCount)
	c.expect(ctx, t, owner, http.MethodPut, accessPath+"/inventory/"+shared+"/members/"+member.id,
		map[string]string{"role": "editor"}, 204)
	require.Equal(t, "editor", getHome(member).Resources[0].Role)
	c.expect(ctx, t, owner, http.MethodPatch, inventoriesPath+"/"+shared,
		map[string]string{"name": "Обновлённый холодос"}, 204)
	require.Equal(t, "Обновлённый холодос", getHome(member).Resources[0].Name)
	// A resource grant does not replace the global permission to use its module.
	c.expect(ctx, t, admin, http.MethodDelete, grantPath+"/"+member.id+"/inventory", nil, 204)
	withoutModule := getHome(member)
	require.Empty(t, withoutModule.Navigation)
	require.Empty(t, withoutModule.Resources)
	c.expect(ctx, t, member, http.MethodGet, inventoriesPath+"/"+shared, nil, 403)
	c.grantModules(ctx, t, admin, member, "inventory")
	require.Equal(t, []homeResourceView{
		{Module: "inventory", ID: shared, Name: "Обновлённый холодос", Role: "editor"},
	}, getHome(member).Resources)
	// Superuser does not inherit resource ownership.
	for _, resource := range getHome(admin).Resources {
		require.NotEqual(t, shared, resource.ID)
		require.NotEqual(t, private, resource.ID)
	}
	c.expect(ctx, t, owner, http.MethodDelete, accessPath+"/inventory/"+shared+"/members/"+member.id, nil, 204)
	require.Empty(t, getHome(member).Resources)
	c.expect(ctx, t, admin, http.MethodDelete, grantPath+"/"+member.id+"/inventory", nil, 204)
	require.Empty(t, getHome(member).Navigation)

	// An authorized module being unavailable must not produce a false empty preview.
	c.grantModules(ctx, t, admin, member, "inventory", "shopping")
	list := c.createResource(ctx, t, member, shoppingListsPath, map[string]string{"name": "Доступный список"})
	available := []homeResourceView{
		{Module: "shopping", ID: list, Name: "Доступный список", Role: "owner"},
	}
	c.waitJSON(ctx, t, member, homePath, func(collected *assert.CollectT, data []byte) {
		require.Equal(collected, available, decodeJSON[homeView](collected, data).Resources)
	})
	require.NoError(t, env.StopService(ctx, "inventory-service"))
	t.Cleanup(func() { _ = env.StartService(context.Background(), "inventory-service") })
	partial := getHome(member)
	require.Contains(t, partial.UnavailableSections, "inventory")
	require.Equal(t, available, partial.Resources)
	require.NoError(t, env.StartService(ctx, "inventory-service"))
	c.waitJSON(ctx, t, member, homePath, func(collected *assert.CollectT, data []byte) {
		actual := decodeJSON[homeView](collected, data)
		require.Equal(collected, available, actual.Resources)
		require.Empty(collected, actual.UnavailableSections)
	})
}
