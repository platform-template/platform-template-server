package public

import (
	publicapi "recipes/api/server/publicapi"
	"recipes/internal/recipes/app"
)

func NewHandler(svc *app.Service) publicapi.StrictServerInterface {
	return &handler{
		svc: svc,
	}
}

type handler struct {
	svc *app.Service
}
