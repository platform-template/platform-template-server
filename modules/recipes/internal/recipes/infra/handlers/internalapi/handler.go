package internalapi

import (
	"log/slog"

	recipesinternalapi "recipes/api/server/internalapi"
	"recipes/internal/recipes/app"
)

func NewHandler(svc *app.Service, logger *slog.Logger) recipesinternalapi.RecipesServiceServer {
	return &handler{
		svc:    svc,
		logger: logger,
	}
}

type handler struct {
	svc    *app.Service
	logger *slog.Logger
	recipesinternalapi.UnimplementedRecipesServiceServer
}
