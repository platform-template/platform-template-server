//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"e2e/internal/helpers"
)

func TestSharedResourceNotification(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	owner := suite.CreateUser(ctx, t, "Owner")
	member := suite.CreateUser(ctx, t, "Member")
	c.GrantModules(ctx, t, admin, owner, "inventory")
	c.GrantModules(ctx, t, admin, member, "inventory")
	inventory := c.CreateResource(
		ctx, t, owner, helpers.InventoriesPath,
		map[string]string{"name": "Shared stock"},
	)
	unreadPath := helpers.NotificationsPath + "/unread-count"
	type unreadView struct {
		Count int64
	}
	require.Zero(t, helpers.GetJSON[unreadView](ctx, t, c, member, unreadPath).Count)
	home := helpers.GetJSON[helpers.HomeView](ctx, t, c, member, helpers.HomePath)
	require.Zero(t, home.UnreadCount)
	require.Empty(t, home.UnavailableSections)

	c.Expect(
		ctx,
		t,
		owner,
		http.MethodPost,
		helpers.InventoriesPath+"/"+inventory+"/members",
		map[string]string{
			"userId": member.ID,
			"role":   "viewer",
		},
		http.StatusNoContent,
	)
	helpers.WaitEqual(ctx, t, c, member, unreadPath, unreadView{
		Count: 1,
	})
	c.WaitJSON(ctx, t, member, helpers.HomePath, func(a *assert.CollectT, data []byte) {
		home := helpers.DecodeJSON[helpers.HomeView](a, data)
		require.Empty(a, home.UnavailableSections)
		require.EqualValues(a, 1, home.UnreadCount)
	})
	notifications := helpers.GetJSON[helpers.NotificationList](
		ctx, t, c, member, helpers.NotificationsPath+"?unreadOnly=true",
	)
	require.Len(t, notifications.Notifications, 1)
	require.Equal(t, "access.granted", notifications.Notifications[0].Kind)

	c.Expect(
		ctx,
		t,
		member,
		http.MethodPatch,
		helpers.NotificationsPath+"/"+notifications.Notifications[0].ID+"/read",
		nil,
		http.StatusNoContent,
	)
	require.Zero(t, helpers.GetJSON[unreadView](ctx, t, c, member, unreadPath).Count)
	home = helpers.GetJSON[helpers.HomeView](ctx, t, c, member, helpers.HomePath)
	require.Empty(t, home.UnavailableSections)
	require.Zero(t, home.UnreadCount)
}
