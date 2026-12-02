package public

import (
	"context"

	publicapi "subscription/api/server/publicapi"
	"subscription/internal/subscription/app"
)

func NewHandler(svc *app.Service, subscriptions *app.SubscriptionService) publicapi.StrictServerInterface {
	return &handler{
		svc:           svc,
		subscriptions: subscriptions,
	}
}

type handler struct {
	svc           *app.Service
	subscriptions *app.SubscriptionService
}

func (h handler) Echo(ctx context.Context, req publicapi.EchoRequestObject) (publicapi.EchoResponseObject, error) {
	id, err := h.svc.Echo(ctx, req.Body.Body)
	if err != nil {
		return nil, err
	}

	return publicapi.Echo200JSONResponse{
		OperationID: id.String(),
	}, nil
}
