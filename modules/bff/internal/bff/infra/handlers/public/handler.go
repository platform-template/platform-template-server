package public

import (
	publicapi "bff/api/server/publicapi"
	"bff/internal/bff/app"
)

func NewHandler(bootstrap *app.BootstrapService) publicapi.StrictServerInterface {
	return &handler{bootstrap: bootstrap}
}

type handler struct {
	bootstrap *app.BootstrapService
}
