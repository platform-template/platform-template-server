package public

import (
	publicapi "mealplanner/api/server/publicapi"
	"mealplanner/internal/mealplanner/app"
)

func NewHandler(svc *app.Service) publicapi.StrictServerInterface {
	return &handler{
		svc: svc,
	}
}

type handler struct {
	svc *app.Service
}
