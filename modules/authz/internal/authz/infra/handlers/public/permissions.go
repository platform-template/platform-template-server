package public

import (
	"context"
	"errors"
	"uuid"

	publicapi "authz/api/server/publicapi"
	"authz/internal/authz/app"
	"authz/internal/authz/domain"

	openapitypes "github.com/oapi-codegen/runtime/types"
)

func (h *handler) ListOwnPermissions(
	ctx context.Context,
	_ publicapi.ListOwnPermissionsRequestObject,
) (publicapi.ListOwnPermissionsResponseObject, error) {
	actor, err := h.actor(ctx)
	if errors.Is(err, errAuthentication) {
		return publicapi.ListOwnPermissions401Response{}, nil
	}
	if err != nil {
		return publicapi.ListOwnPermissions500Response{}, nil
	}
	result, err := h.svc.ListOwnPermissions(ctx, actor)
	if err != nil {
		return publicapi.ListOwnPermissions500Response{}, nil
	}
	return publicapi.ListOwnPermissions200JSONResponse(
		permissionsResponse(result),
	), nil
}

func (h *handler) ListUserPermissions(
	ctx context.Context,
	req publicapi.ListUserPermissionsRequestObject,
) (publicapi.ListUserPermissionsResponseObject, error) {
	actor, err := h.actor(ctx)
	if errors.Is(err, errAuthentication) {
		return publicapi.ListUserPermissions401Response{}, nil
	}
	if err != nil {
		return publicapi.ListUserPermissions500Response{}, nil
	}
	result, err := h.svc.ListUserPermissions(
		ctx,
		actor,
		uuid.UUID(req.UserId),
	)
	switch {
	case errors.Is(err, app.ErrPermissionDenied):
		return publicapi.ListUserPermissions403Response{}, nil
	case errors.Is(err, domain.ErrInvalidUserID):
		return publicapi.ListUserPermissions400Response{}, nil
	case err != nil:
		return publicapi.ListUserPermissions500Response{}, nil
	}
	return publicapi.ListUserPermissions200JSONResponse(
		permissionsResponse(result),
	), nil
}

func permissionsResponse(result domain.Permissions) publicapi.Permissions {
	grants := make([]publicapi.EffectiveGrant, 0, len(result.Grants))
	for _, grant := range result.Grants {
		sources := make([]publicapi.GrantSource, 0, len(grant.Sources))
		for _, source := range grant.Sources {
			sources = append(sources, publicapi.GrantSource{
				Kind:      publicapi.GrantSourceKind(source.Kind),
				GrantedAt: source.GrantedAt,
				GrantedBy: (*openapitypes.UUID)(source.GrantedBy),
				SourceId:  (*openapitypes.UUID)(source.SourceID),
				ExpiresAt: source.ExpiresAt,
			})
		}
		grants = append(grants, publicapi.EffectiveGrant{
			ModuleKey: grant.ModuleKey.String(),
			Sources:   sources,
		})
	}
	return publicapi.Permissions{
		Superuser: result.Superuser,
		Grants:    grants,
	}
}
