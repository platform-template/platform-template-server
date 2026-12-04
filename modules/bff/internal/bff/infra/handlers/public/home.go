package public

import (
	"context"

	publicapi "bff/api/server/publicapi"
)

func (h handler) GetHome(
	ctx context.Context,
	_ publicapi.GetHomeRequestObject,
) (publicapi.GetHomeResponseObject, error) {
	token, err := sessionToken(ctx)
	if err != nil {
		return publicapi.GetHome401Response{}, nil
	}
	home, err := h.bootstrap.GetHome(ctx, token)
	if err != nil {
		if bootstrapError(err) == 401 {
			return publicapi.GetHome401Response{}, nil
		}
		return publicapi.GetHome503Response{}, nil
	}
	navigation := make([]publicapi.NavigationItem, 0, len(home.Navigation))
	for _, item := range home.Navigation {
		navigation = append(navigation, publicapi.NavigationItem{Id: item.ID, Label: item.Label, Path: item.Path})
	}
	resources := make([]publicapi.HomeResource, 0, len(home.Resources))
	for _, item := range home.Resources {
		resources = append(resources, publicapi.HomeResource{
			Id:     item.ID,
			Module: publicapi.HomeResourceModule(item.Module),
			Name:   item.Name,
			Role:   publicapi.HomeResourceRole(item.Role),
		})
	}
	unavailable := make([]publicapi.HomeUnavailableSections, 0, len(home.UnavailableSections))
	for _, section := range home.UnavailableSections {
		unavailable = append(unavailable, publicapi.HomeUnavailableSections(section))
	}
	return publicapi.GetHome200JSONResponse{
		Bootstrap: publicapi.Bootstrap{
			UserId:        home.Bootstrap.UserID.String(),
			Authenticated: home.Bootstrap.Authenticated,
			Modules:       home.Bootstrap.Modules,
			Superuser:     home.Bootstrap.Superuser,
		},
		Profile: publicapi.Profile{
			UserId:     home.Profile.UserID.String(),
			FirstName:  home.Profile.FirstName,
			LastName:   home.Profile.LastName,
			MiddleName: home.Profile.MiddleName,
			Login:      home.Profile.Login,
			Email:      home.Profile.Email,
		},
		Navigation:          navigation,
		Resources:           resources,
		UnreadCount:         home.UnreadCount,
		UnavailableSections: unavailable,
	}, nil
}
