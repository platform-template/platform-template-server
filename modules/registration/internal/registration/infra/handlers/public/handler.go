package public

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	publicapi "registration/api/server/publicapi"
	"registration/internal/registration/app"
)

type handler struct {
	svc *app.RegistrationCoordinator
}

func NewHandler(svc *app.RegistrationCoordinator) publicapi.StrictServerInterface {
	return &handler{svc: svc}
}

func (h *handler) Register(
	ctx context.Context,
	req publicapi.RegisterRequestObject,
) (publicapi.RegisterResponseObject, error) {
	if req.Body == nil {
		return registrationResponse{status: http.StatusBadRequest}, nil
	}

	body := req.Body
	if strings.TrimSpace(body.FirstName) == "" ||
		strings.TrimSpace(body.LastName) == "" ||
		strings.TrimSpace(body.Login) == "" ||
		strings.TrimSpace(string(body.Email)) == "" {
		return registrationResponse{status: http.StatusBadRequest}, nil
	}

	middleName := ""
	if body.MiddleName != nil {
		middleName = *body.MiddleName
	}

	userID, err := h.svc.Register(ctx, app.RegisterInput{
		FirstName:  body.FirstName,
		LastName:   body.LastName,
		MiddleName: middleName,
		Login:      body.Login,
		Email:      string(body.Email),
		Password:   body.Password,
	})
	if err != nil {
		switch {
		case errors.Is(err, app.ErrRegistrationPending):
			return registrationResponse{status: http.StatusServiceUnavailable}, nil

		case errors.Is(err, app.ErrInvalidUserData):
			return registrationResponse{status: http.StatusBadRequest}, nil

		case errors.Is(err, app.ErrLoginAlreadyExists):
			return registrationResponse{status: http.StatusConflict}, nil

		default:
			return nil, err
		}
	}

	return registrationResponse{
		status: http.StatusCreated,
		userID: userID.String(),
	}, nil
}

type registrationResponse struct {
	status int
	userID string
}

func (r registrationResponse) VisitRegisterResponse(w http.ResponseWriter) error {
	if r.status != http.StatusCreated {
		http.Error(w, http.StatusText(r.status), r.status)
		return nil
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	return json.NewEncoder(w).Encode(struct {
		UserID string `json:"userId"`
	}{UserID: r.userID})
}
