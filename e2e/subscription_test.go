//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const subscriptionPath = "/subscription/api/public/v1/subscriptions"
const subscriptionWorker = "subscription-worker"

type subscriptionView struct {
	ID                 string
	Status             string
	ExpiresAt          *time.Time
	Modules            []string
	NotificationQueued bool
}

func paymentPath(user systemUser, id string) string {
	return "/subscription/api/public/v1/users/" + user.id + "/subscriptions/" + id + "/payment"
}

func startSubscription(ctx context.Context, t *testing.T, c systemHTTP, user systemUser) string {
	t.Helper()
	id := uuid.NewString()
	c.expect(ctx, t, user, http.MethodPost, subscriptionPath, map[string]string{"id": id}, 202)
	waitSubscription(ctx, t, c, user, id, "pending_payment")
	return id
}

func waitSubscription(
	ctx context.Context,
	t *testing.T,
	c systemHTTP,
	user systemUser,
	id, state string,
) subscriptionView {
	t.Helper()
	var result subscriptionView
	require.EventuallyWithT(t, func(collected *assert.CollectT) {
		code, data, err := c.call(ctx, user, http.MethodGet, subscriptionPath+"/"+id, nil, nil)
		require.NoError(collected, err)
		require.Equal(collected, http.StatusOK, code, "%s", data)
		record := decodeJSON[subscriptionView](collected, data)
		require.Equal(collected, id, record.ID)
		require.Equal(collected, state, record.Status)
		result = record
	}, 50*time.Second, 250*time.Millisecond)
	return result
}

func TestSubscriptionTemporalRecoveryAndExpiration(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	user := createSystemUser(ctx, t, "Subscription customer")
	other := createSystemUser(ctx, t, "Subscription stranger")
	// A manual grant must survive expiration of the paid plan.
	c.grantModules(ctx, t, admin, user, "inventory")
	id := startSubscription(ctx, t, c, user)
	c.expect(ctx, t, user, http.MethodPost, subscriptionPath, map[string]string{"id": id}, 202)
	c.expect(ctx, t, other, http.MethodGet, subscriptionPath+"/"+id, nil, 404)
	c.expect(ctx, t, systemUser{}, http.MethodGet, subscriptionPath+"/"+id, nil, 401)
	c.expect(ctx, t, user, http.MethodPost, paymentPath(user, id), map[string]bool{"approved": true}, 403)
	c.expect(ctx, t, user, http.MethodGet, shoppingListsPath, nil, 403)

	// A signal sent with the worker offline is stored in Temporal's history.
	require.NoError(t, env.StopService(ctx, subscriptionWorker))
	t.Cleanup(func() { _ = env.StartService(context.Background(), subscriptionWorker) })
	code, data, headers, err := c.callWithHeaders(ctx, admin, http.MethodPost, paymentPath(user, id),
		map[string]bool{"approved": true}, nil)
	require.NoError(t, err)
	require.Equal(t, 202, code, "%s", data)
	requestID := headers.Get("X-Request-ID")
	require.NotEmpty(t, requestID)
	c.expect(ctx, t, user, http.MethodGet, shoppingListsPath, nil, 403)
	require.NoError(t, env.StartService(ctx, subscriptionWorker))
	active := waitSubscription(ctx, t, c, user, id, "active")
	require.NotNil(t, active.ExpiresAt)
	require.Equal(t, []string{"inventory", "mealplanner", "recipes", "shopping"}, active.Modules)
	c.expect(ctx, t, user, http.MethodGet, shoppingListsPath, nil, 200)
	view := decodeJSON[bootstrapView](t, c.expect(ctx, t, user, http.MethodGet, bootstrapPath, nil, 200))
	require.Equal(t, active.Modules, view.Modules)
	c.expect(ctx, t, admin, http.MethodPost, paymentPath(user, id), map[string]bool{"approved": false}, 409)
	assertRequestAudit(ctx, t, c, admin, requestID, "subscription.activating", "subscription.active")
	c.waitJSON(ctx, t, user, notificationsPath, func(collected *assert.CollectT, data []byte) {
		var count int
		for _, notification := range decodeJSON[notificationList](collected, data).Notifications {
			if notification.Kind == "subscription.activated" {
				count++
			}
		}
		require.Equal(collected, 1, count)
	})

	// Expiration cannot depend on worker availability: Authz excludes expired
	// sources by timestamp even before the workflow's final cleanup activity.
	require.NoError(t, env.StopService(ctx, subscriptionWorker))
	require.EventuallyWithT(t, func(collected *assert.CollectT) {
		code, _, err := c.call(ctx, user, http.MethodGet, shoppingListsPath, nil, nil)
		require.NoError(collected, err)
		require.Equal(collected, 403, code)
	}, 45*time.Second, 500*time.Millisecond)
	c.expect(ctx, t, user, http.MethodGet, productPath, nil, 200)
	require.NoError(t, env.StartService(ctx, subscriptionWorker))
	waitSubscription(ctx, t, c, user, id, "expired")
	c.expect(ctx, t, user, http.MethodPost, subscriptionPath, map[string]string{"id": id}, 202)
	c.expect(ctx, t, user, http.MethodGet, shoppingListsPath, nil, 403)
}

func TestSubscriptionTemporalCompensation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	user := createSystemUser(ctx, t, "Compensated customer")
	c.grantModules(ctx, t, admin, user, "inventory")
	id := startSubscription(ctx, t, c, user)
	require.NoError(t, env.StopService(ctx, subscriptionWorker))
	t.Cleanup(func() { _ = env.StartService(context.Background(), subscriptionWorker) })
	c.expect(ctx, t, admin, http.MethodPost, paymentPath(user, id), map[string]bool{"approved": true}, 202)
	require.NoError(t, env.StopService(ctx, "authz-service"))
	t.Cleanup(func() { _ = env.StartService(context.Background(), "authz-service") })
	require.NoError(t, env.StartService(ctx, subscriptionWorker))
	waitSubscription(ctx, t, c, user, id, "compensating")
	require.NoError(t, env.StartService(ctx, "authz-service"))
	waitSubscription(ctx, t, c, user, id, "refunded")
	// Temporal's internal Authz client can reconnect before Gateway's
	// interceptor connection. Wait for readiness via the public transport.
	c.waitJSON(ctx, t, admin, productPath, func(_ *assert.CollectT, _ []byte) {})
	c.expect(ctx, t, user, http.MethodGet, shoppingListsPath, nil, 403)
	c.expect(ctx, t, user, http.MethodGet, productPath, nil, 200)
	c.waitJSON(ctx, t, user, bootstrapPath, func(collected *assert.CollectT, data []byte) {
		view := decodeJSON[bootstrapView](collected, data)
		require.Equal(collected, []string{"inventory"}, view.Modules)
	})
	c.expect(ctx, t, admin, http.MethodPost, paymentPath(user, id), map[string]bool{"approved": true}, 409)
}

func TestSubscriptionCancellationPreservesOtherSources(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	user := createSystemUser(ctx, t, "Subscription cancellation customer")
	other := createSystemUser(ctx, t, "Subscription cancellation stranger")
	c.grantModules(ctx, t, admin, user, "inventory")
	pending := startSubscription(ctx, t, c, user)
	c.expect(ctx, t, other, http.MethodPost, subscriptionPath+"/"+pending+"/cancel", nil, 404)
	c.expect(ctx, t, user, http.MethodPost, subscriptionPath+"/"+pending+"/cancel", nil, 202)
	waitSubscription(ctx, t, c, user, pending, "cancelled")
	c.expect(ctx, t, admin, http.MethodPost, paymentPath(user, pending), map[string]bool{"approved": true}, 409)
	active := startSubscription(ctx, t, c, user)
	c.expect(ctx, t, admin, http.MethodPost, paymentPath(user, active), map[string]bool{"approved": true}, 202)
	waitSubscription(ctx, t, c, user, active, "active")
	c.expect(ctx, t, user, http.MethodGet, shoppingListsPath, nil, 200)
	c.expect(ctx, t, user, http.MethodPost, subscriptionPath+"/"+active+"/cancel", nil, 202)
	waitSubscription(ctx, t, c, user, active, "cancelled")
	c.expect(ctx, t, user, http.MethodPost, subscriptionPath+"/"+active+"/cancel", nil, 202)
	c.expect(ctx, t, user, http.MethodGet, shoppingListsPath, nil, 403)
	c.expect(ctx, t, user, http.MethodGet, productPath, nil, 200)
	type historyView struct{ Subscriptions []subscriptionView }
	history := decodeJSON[historyView](t, c.expect(ctx, t, user, http.MethodGet, subscriptionPath, nil, 200))
	require.Len(t, history.Subscriptions, 2)
	for _, record := range history.Subscriptions {
		require.Equal(t, "cancelled", record.Status)
	}
	otherHistory := decodeJSON[historyView](t, c.expect(ctx, t, other, http.MethodGet, subscriptionPath, nil, 200))
	require.Empty(t, otherHistory.Subscriptions)
	adminPath := "/subscription/api/public/v1/users/" + user.id + "/subscriptions"
	c.expect(ctx, t, other, http.MethodGet, adminPath, nil, 403)
	require.Len(
		t,
		decodeJSON[historyView](t, c.expect(ctx, t, admin, http.MethodGet, adminPath, nil, 200)).Subscriptions,
		2,
	)
}

func TestSubscriptionCancellationPreservesAnotherSubscription(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	user := createSystemUser(ctx, t, "Overlapping subscriptions")
	first := startSubscription(ctx, t, c, user)
	second := startSubscription(ctx, t, c, user)
	for _, id := range []string{first, second} {
		c.expect(ctx, t, admin, http.MethodPost, paymentPath(user, id), map[string]bool{"approved": true}, 202)
		waitSubscription(ctx, t, c, user, id, "active")
	}
	path := grantPath + "/me"
	before := decodeJSON[permissionView](t, c.expect(ctx, t, user, http.MethodGet, path, nil, 200))
	require.Len(t, before.Grants, 4)
	for _, grant := range before.Grants {
		require.Len(t, grant.Sources, 2)
		var ids []string
		for _, source := range grant.Sources {
			require.Equal(t, "subscription", source.Kind)
			require.NotNil(t, source.SourceID)
			ids = append(ids, *source.SourceID)
		}
		require.ElementsMatch(t, []string{first, second}, ids)
	}

	c.expect(ctx, t, user, http.MethodPost, subscriptionPath+"/"+first+"/cancel", nil, 202)
	waitSubscription(ctx, t, c, user, first, "cancelled")
	c.expect(ctx, t, user, http.MethodGet, shoppingListsPath, nil, 200)
	after := decodeJSON[permissionView](t, c.expect(ctx, t, user, http.MethodGet, path, nil, 200))
	require.Len(t, after.Grants, 4)
	for _, grant := range after.Grants {
		require.Len(t, grant.Sources, 1)
		require.Equal(t, "subscription", grant.Sources[0].Kind)
		require.Equal(t, &second, grant.Sources[0].SourceID)
	}

	c.expect(ctx, t, user, http.MethodPost, subscriptionPath+"/"+second+"/cancel", nil, 202)
	waitSubscription(ctx, t, c, user, second, "cancelled")
	c.expect(ctx, t, user, http.MethodGet, shoppingListsPath, nil, 403)
	final := decodeJSON[permissionView](t, c.expect(ctx, t, user, http.MethodGet, path, nil, 200))
	require.Empty(t, final.Grants)
}

func TestSubscriptionHistoryPagination(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	c := newSystemHTTP(ctx, t)
	admin := adminUser(ctx, t)
	user := createSystemUser(ctx, t, "Subscription history customer")
	first := startSubscription(ctx, t, c, user)
	second := startSubscription(ctx, t, c, user)
	type historyView struct {
		Subscriptions         []subscriptionView
		TermSeconds           int64
		PaymentTimeoutSeconds int64
	}
	adminPath := "/subscription/api/public/v1/users/" + user.id + "/subscriptions"
	for _, path := range []string{subscriptionPath, adminPath} {
		actor := user
		if path == adminPath {
			actor = admin
		}
		page := decodeJSON[historyView](t, c.expect(ctx, t, actor, http.MethodGet, path+"?limit=1&offset=0", nil, 200))
		require.Len(t, page.Subscriptions, 1)
		require.Equal(t, second, page.Subscriptions[0].ID)
		require.Positive(t, page.TermSeconds)
		require.Positive(t, page.PaymentTimeoutSeconds)
		next := decodeJSON[historyView](t, c.expect(ctx, t, actor, http.MethodGet, path+"?limit=1&offset=1", nil, 200))
		require.Len(t, next.Subscriptions, 1)
		require.Equal(t, first, next.Subscriptions[0].ID)
		empty := decodeJSON[historyView](t, c.expect(ctx, t, actor, http.MethodGet, path+"?limit=1&offset=2", nil, 200))
		require.NotNil(t, empty.Subscriptions)
		require.Empty(t, empty.Subscriptions)
		for _, query := range []string{"?limit=0", "?limit=101", "?offset=-1", "?offset=2147483648"} {
			c.expect(ctx, t, actor, http.MethodGet, path+query, nil, 400)
		}
	}
	c.expect(ctx, t, systemUser{}, http.MethodGet, subscriptionPath, nil, 401)
}
