package public

import (
	publicapi "shopping/api/server/publicapi"
	"shopping/internal/shopping/app"
)

func NewHandler(svc *app.Service) publicapi.StrictServerInterface {
	return &handler{
		svc: svc,
	}
}

type handler struct {
	svc *app.Service
}
