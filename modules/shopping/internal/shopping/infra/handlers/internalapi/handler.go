package internalapi

import (
	"log/slog"

	shoppinginternalapi "shopping/api/server/internalapi"
	"shopping/internal/shopping/app"
)

func NewHandler(svc *app.Service, logger *slog.Logger) shoppinginternalapi.ShoppingServiceServer {
	return &handler{
		svc:    svc,
		logger: logger,
	}
}

type handler struct {
	svc    *app.Service
	logger *slog.Logger
	shoppinginternalapi.UnimplementedShoppingServiceServer
}
