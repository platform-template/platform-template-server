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

func TestSubscriptionCancellationPreservesOtherSources(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	user := suite.CreateUser(ctx, t, "Subscription cancellation customer")
	other := suite.CreateUser(ctx, t, "Subscription cancellation stranger")
	c.GrantModules(ctx, t, admin, user, "inventory")
	pending := helpers.StartSubscription(ctx, t, c, user)
	c.Expect(
		ctx,
		t,
		other,
		http.MethodPost,
		helpers.SubscriptionPath+"/"+pending+"/cancel",
		nil,
		404,
	)
	c.Expect(
		ctx,
		t,
		user,
		http.MethodPost,
		helpers.SubscriptionPath+"/"+pending+"/cancel",
		nil,
		202,
	)
	helpers.WaitSubscription(ctx, t, c, user, pending, "cancelled")
	c.Expect(
		ctx,
		t,
		admin,
		http.MethodPost,
		helpers.PaymentPath(user, pending),
		map[string]bool{"approved": true},
		409,
	)
	active := helpers.StartSubscription(ctx, t, c, user)
	c.Expect(
		ctx,
		t,
		admin,
		http.MethodPost,
		helpers.PaymentPath(user, active),
		map[string]bool{"approved": true},
		202,
	)
	subscription := helpers.WaitSubscription(ctx, t, c, user, active, "active")
	require.NotNil(t, subscription.ExpiresAt)
	require.ElementsMatch(
		t,
		[]string{"inventory", "mealplanner", "recipes", "shopping"},
		subscription.Modules,
	)
	c.Expect(ctx, t, user, http.MethodGet, helpers.ShoppingListsPath, nil, 200)
	c.Expect(ctx, t, user, http.MethodPost, helpers.SubscriptionPath+"/"+active+"/cancel", nil, 202)
	helpers.WaitSubscription(ctx, t, c, user, active, "cancelled")
	c.Expect(ctx, t, user, http.MethodPost, helpers.SubscriptionPath+"/"+active+"/cancel", nil, 202)
	c.Expect(ctx, t, user, http.MethodGet, helpers.ShoppingListsPath, nil, 403)
	c.Expect(ctx, t, user, http.MethodGet, helpers.ProductPath, nil, 200)
	type historyView struct{ Subscriptions []helpers.SubscriptionView }
	history := helpers.GetJSON[historyView](ctx, t, c, user, helpers.SubscriptionPath)
	require.Len(t, history.Subscriptions, 2)
	for _, record := range history.Subscriptions {
		require.Equal(t, "cancelled", record.Status)
	}
	otherHistory := helpers.GetJSON[historyView](ctx, t, c, other, helpers.SubscriptionPath)
	require.Empty(t, otherHistory.Subscriptions)
	adminPath := "/subscription/api/public/v1/users/" + user.ID + "/subscriptions"
	c.Expect(ctx, t, other, http.MethodGet, adminPath, nil, 403)
	require.Len(
		t,
		helpers.GetJSON[historyView](ctx, t, c, admin, adminPath).Subscriptions,
		2,
	)
}

func TestSubscriptionCancellationPreservesAnotherSubscription(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	user := suite.CreateUser(ctx, t, "Overlapping subscriptions")
	first := helpers.StartSubscription(ctx, t, c, user)
	second := helpers.StartSubscription(ctx, t, c, user)
	for _, id := range []string{first, second} {
		c.Expect(
			ctx,
			t,
			admin,
			http.MethodPost,
			helpers.PaymentPath(user, id),
			map[string]bool{"approved": true},
			202,
		)
		helpers.WaitSubscription(ctx, t, c, user, id, "active")
	}
	path := helpers.GrantPath + "/me"
	c.Expect(ctx, t, user, http.MethodGet, helpers.ShoppingListsPath, nil, 200)

	c.Expect(ctx, t, user, http.MethodPost, helpers.SubscriptionPath+"/"+first+"/cancel", nil, 202)
	helpers.WaitSubscription(ctx, t, c, user, first, "cancelled")
	c.Expect(ctx, t, user, http.MethodGet, helpers.ShoppingListsPath, nil, 200)
	c.Expect(ctx, t, user, http.MethodPost, helpers.SubscriptionPath+"/"+second+"/cancel", nil, 202)
	helpers.WaitSubscription(ctx, t, c, user, second, "cancelled")
	c.Expect(ctx, t, user, http.MethodGet, helpers.ShoppingListsPath, nil, 403)
	final := helpers.GetJSON[helpers.PermissionView](ctx, t, c, user, path)
	require.Empty(t, final.Grants)
}

func TestSubscriptionHistoryPagination(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := suite.HTTP(ctx, t)
	admin := suite.Admin(ctx, t)
	user := suite.CreateUser(ctx, t, "Subscription history customer")
	first := helpers.StartSubscription(ctx, t, c, user)
	second := helpers.StartSubscription(ctx, t, c, user)
	type historyView struct {
		Subscriptions         []helpers.SubscriptionView
		TermSeconds           int64
		PaymentTimeoutSeconds int64
	}
	adminPath := "/subscription/api/public/v1/users/" + user.ID + "/subscriptions"
	for _, path := range []string{helpers.SubscriptionPath, adminPath} {
		actor := user
		if path == adminPath {
			actor = admin
		}
		page := helpers.GetJSON[historyView](ctx, t, c, actor, path+"?limit=1&offset=0")
		require.Len(t, page.Subscriptions, 1)
		require.Equal(t, second, page.Subscriptions[0].ID)
		require.Positive(t, page.TermSeconds)
		require.Positive(t, page.PaymentTimeoutSeconds)
		next := helpers.GetJSON[historyView](ctx, t, c, actor, path+"?limit=1&offset=1")
		require.Len(t, next.Subscriptions, 1)
		require.Equal(t, first, next.Subscriptions[0].ID)
		empty := helpers.GetJSON[historyView](ctx, t, c, actor, path+"?limit=1&offset=2")
		require.NotNil(t, empty.Subscriptions)
		require.Empty(t, empty.Subscriptions)
		for _, query := range []string{"?limit=0", "?limit=101", "?offset=-1", "?offset=2147483648"} {
			c.Expect(ctx, t, actor, http.MethodGet, path+query, nil, 400)
		}
	}
	c.Expect(ctx, t, helpers.User{}, http.MethodGet, helpers.SubscriptionPath, nil, 401)
}
