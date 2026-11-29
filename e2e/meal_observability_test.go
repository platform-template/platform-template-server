//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const notificationsPath = "/notifications/api/public/v1/notifications"
const auditPath = "/audit/api/public/v1/audit/entries"

type notificationView struct {
	ID     string
	Kind   string
	ReadAt *string
}

type notificationList struct {
	Notifications []notificationView
}

func checkMealAuditAndNotifications(
	ctx context.Context,
	t *testing.T,
	c systemHTTP,
	admin, owner, member systemUser,
	itemID, demandID string,
) {
	t.Helper()
	c.expect(ctx, t, member, http.MethodGet, auditPath, nil, 403)
	c.expect(ctx, t, systemUser{}, http.MethodGet, auditPath, nil, 401)
	c.expect(ctx, t, systemUser{}, http.MethodGet, notificationsPath, nil, 401)
	for _, target := range []struct {
		id, action string
		count      int
	}{
		{itemID, "meal_item.planning_requested", 1},
		{itemID, "meal_item.completed", 1},
		{itemID, "allocation.consumed", 1},
		{demandID, "shopping_purchase.confirmed", 2},
	} {
		query := url.Values{"targetId": {target.id}, "action": {target.action}}
		c.waitJSON(ctx, t, admin, auditPath+"?"+query.Encode(), func(collected *assert.CollectT, data []byte) {
			result := decodeJSON[struct {
				Entries []struct {
					EventID  string
					Action   string
					TargetID string
				}
			}](collected, data)
			require.Len(collected, result.Entries, target.count)
			ids := make(map[string]bool)
			for _, entry := range result.Entries {
				require.Equal(collected, target.action, entry.Action)
				require.Equal(collected, target.id, entry.TargetID)
				require.NotEmpty(collected, entry.EventID)
				require.False(collected, ids[entry.EventID])
				ids[entry.EventID] = true
			}
		})
	}
	var shortage, ready notificationView
	c.waitJSON(ctx, t, owner, notificationsPath, func(collected *assert.CollectT, data []byte) {
		for _, notification := range decodeJSON[notificationList](collected, data).Notifications {
			if notification.Kind == "meal_item.shortage_detected" {
				shortage = notification
			}
		}
		require.NotEmpty(collected, shortage.ID)
	})
	c.waitJSON(ctx, t, member, notificationsPath, func(collected *assert.CollectT, data []byte) {
		for _, notification := range decodeJSON[notificationList](collected, data).Notifications {
			if notification.Kind == "meal_item.ready" {
				ready = notification
			}
		}
		require.NotEmpty(collected, ready.ID)
	})
	require.Nil(t, ready.ReadAt)
	// Neither an external identity header nor an authenticated caller may read
	// another user's notification.
	code, _, err := c.call(ctx, owner, http.MethodPatch, notificationsPath+"/"+ready.ID+"/read", nil,
		http.Header{"X-Auth-User": {member.id}})
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, code)
	code, _, err = c.call(ctx, member, http.MethodGet, auditPath, nil,
		http.Header{"X-Auth-User": {admin.id}})
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, code)
	c.expect(ctx, t, owner, http.MethodPatch, notificationsPath+"/"+ready.ID+"/read", nil, 404)
	code, _, err = c.call(ctx, member, http.MethodPatch, notificationsPath+"/"+ready.ID+"/read", nil,
		http.Header{"Origin": {"https://example.org"}})
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, code)
	beforeRead := decodeJSON[notificationList](t, c.expect(ctx, t, member, http.MethodGet, notificationsPath, nil, 200))
	require.Contains(t, beforeRead.Notifications, ready)
	c.expect(ctx, t, member, http.MethodPatch, notificationsPath+"/"+ready.ID+"/read", nil, 204)
	c.expect(ctx, t, member, http.MethodPatch, notificationsPath+"/"+ready.ID+"/read", nil, 204)
	c.waitJSON(ctx, t, member, notificationsPath, func(collected *assert.CollectT, data []byte) {
		for _, notification := range decodeJSON[notificationList](collected, data).Notifications {
			if notification.ID == ready.ID {
				require.NotNil(collected, notification.ReadAt)
				return
			}
		}
		require.Fail(collected, "read notification missing")
	})
	c.expect(ctx, t, member, http.MethodGet, notificationsPath+"/unread-count", nil, 200)
}
