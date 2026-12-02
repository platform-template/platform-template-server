package internalapi

import (
	"context"
	"log/slog"

	"github.com/distributed-programming-2026/go-sdk/pkg/logging"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	subscriptioninternalapi "subscription/api/server/internalapi"
	"subscription/internal/subscription/app"
)

func NewHandler(svc *app.Service, logger *slog.Logger) subscriptioninternalapi.SubscriptionServiceServer {
	return &handler{
		svc:    svc,
		logger: logger,
	}
}

type handler struct {
	svc    *app.Service
	logger *slog.Logger
	subscriptioninternalapi.UnimplementedSubscriptionServiceServer
}

func (h handler) Echo(
	ctx context.Context,
	req *subscriptioninternalapi.EchoRequest,
) (*subscriptioninternalapi.EchoResponse, error) {
	id, err := h.svc.Echo(ctx, req.Body)
	if err != nil {
		h.logger.ErrorContext(ctx, "echo failed", logging.Error(err))
		return nil, status.Error(codes.Internal, "echo failed")
	}

	return &subscriptioninternalapi.EchoResponse{
		OperationID: id.String(),
	}, nil
}
