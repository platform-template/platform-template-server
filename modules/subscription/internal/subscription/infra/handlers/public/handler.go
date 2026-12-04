package public

import (
	publicapi "subscription/api/server/publicapi"
	"subscription/internal/subscription/app"
)

func NewHandler(subscriptions *app.SubscriptionService) publicapi.StrictServerInterface {
	return &handler{
		subscriptions: subscriptions,
	}
}

type handler struct {
	subscriptions *app.SubscriptionService
}
