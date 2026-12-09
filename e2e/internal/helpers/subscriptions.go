package helpers

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const SubscriptionPath = "/subscription/api/public/v1/subscriptions"

type SubscriptionView struct {
	ID        string
	Status    string
	ExpiresAt *time.Time
	Modules   []string
}

func PaymentPath(user User, id string) string {
	return "/subscription/api/public/v1/users/" + user.ID + "/subscriptions/" + id + "/payment"
}

func StartSubscription(ctx context.Context, t *testing.T, c HTTP, user User) string {
	t.Helper()
	id := uuid.NewString()
	c.Expect(ctx, t, user, http.MethodPost, SubscriptionPath, map[string]string{"id": id}, 202)
	WaitSubscription(ctx, t, c, user, id, "pending_payment")
	return id
}

func WaitSubscription(
	ctx context.Context,
	t *testing.T,
	c HTTP,
	user User,
	id, state string,
) SubscriptionView {
	t.Helper()
	var result SubscriptionView
	c.waitJSON(
		ctx,
		t,
		user,
		SubscriptionPath+"/"+id,
		50*time.Second,
		250*time.Millisecond,
		func(collected *assert.CollectT, data []byte) {
			record := DecodeJSON[SubscriptionView](collected, data)
			require.Equal(collected, id, record.ID)
			require.Equal(collected, state, record.Status)
			result = record
		},
	)
	return result
}
