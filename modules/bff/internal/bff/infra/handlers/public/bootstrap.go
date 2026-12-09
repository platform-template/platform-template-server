package public

import (
	"context"

	publicapi "bff/api/server/publicapi"
)

func (h handler) GetProfile(
	ctx context.Context,
	_ publicapi.GetProfileRequestObject,
) (publicapi.GetProfileResponseObject, error) {
	token, err := sessionToken(ctx)
	if err != nil {
		return publicapi.GetProfile401Response{}, nil
	}
	profile, err := h.bootstrap.GetProfile(ctx, token)
	if err != nil {
		if bootstrapError(err) == 401 {
			return publicapi.GetProfile401Response{}, nil
		}
		return publicapi.GetProfile503Response{}, nil
	}
	return publicapi.GetProfile200JSONResponse{
		UserId:     profile.UserID.String(),
		FirstName:  profile.FirstName,
		LastName:   profile.LastName,
		MiddleName: profile.MiddleName,
		Login:      profile.Login,
		Email:      profile.Email,
	}, nil
}

func (h handler) GetBootstrap(
	ctx context.Context,
	_ publicapi.GetBootstrapRequestObject,
) (publicapi.GetBootstrapResponseObject, error) {
	token, err := sessionToken(ctx)
	if err != nil {
		return publicapi.GetBootstrap401Response{}, nil
	}
	bootstrap, err := h.bootstrap.GetBootstrap(ctx, token)
	if err != nil {
		if bootstrapError(err) == 401 {
			return publicapi.GetBootstrap401Response{}, nil
		}
		return publicapi.GetBootstrap503Response{}, nil
	}
	return publicapi.GetBootstrap200JSONResponse{
		UserId:        bootstrap.UserID.String(),
		Authenticated: bootstrap.Authenticated,
		Modules:       bootstrap.Modules,
		Superuser:     bootstrap.Superuser,
	}, nil
}
