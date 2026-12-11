package httpapi

import (
	"context"
	"errors"
	"uuid"

	publicapi "identity/api/server/publicapi"
	"identity/internal/identity/app"
	"identity/internal/identity/domain"
)

func pageParams(limit, offset *int) (size, start int) {
	size, start = 25, 0
	if limit != nil {
		size = *limit
	}
	if offset != nil {
		start = *offset
	}
	return size, start
}

func (h *handler) ListUsers(
	ctx context.Context,
	req publicapi.ListUsersRequestObject,
) (publicapi.ListUsersResponseObject, error) {
	if _, ok := userIDFromContext(ctx); !ok {
		return publicapi.ListUsers401Response{}, nil
	}
	search := ""
	if req.Params.Search != nil {
		search = *req.Params.Search
	}
	limit, offset := pageParams(req.Params.Limit, req.Params.Offset)
	users, hasNext, err := h.svc.Search(ctx, search, limit, offset, false)
	if errors.Is(err, app.ErrInvalidSearch) {
		return publicapi.ListUsers400Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]publicapi.Identity, 0, len(users))
	for _, user := range users {
		entry, err := identityResponse(user)
		if err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return publicapi.ListUsers200JSONResponse{
		Users:   result,
		HasNext: hasNext,
	}, nil
}

func (h *handler) GetUser(
	ctx context.Context,
	req publicapi.GetUserRequestObject,
) (publicapi.GetUserResponseObject, error) {
	if _, ok := userIDFromContext(ctx); !ok {
		return publicapi.GetUser401Response{}, nil
	}
	id, err := uuid.Parse(req.Id.String())
	if err != nil || id == uuid.Nil() {
		return publicapi.GetUser400Response{}, nil
	}
	user, err := h.svc.FindByID(ctx, id)
	if errors.Is(err, domain.ErrUserNotFound) {
		return publicapi.GetUser404Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	response, err := identityResponse(user)
	if err != nil {
		return nil, err
	}
	return publicapi.GetUser200JSONResponse(response), nil
}

func directoryResponse(user *domain.User) (publicapi.DirectoryUser, error) {
	identity, err := identityResponse(user)
	if err != nil {
		return publicapi.DirectoryUser{}, err
	}
	return publicapi.DirectoryUser{
		UserId:     identity.UserId,
		FirstName:  identity.FirstName,
		LastName:   identity.LastName,
		MiddleName: identity.MiddleName,
	}, nil
}

func (h *handler) SearchUsers(
	ctx context.Context,
	req publicapi.SearchUsersRequestObject,
) (publicapi.SearchUsersResponseObject, error) {
	if _, ok := userIDFromContext(ctx); !ok {
		return publicapi.SearchUsers401Response{}, nil
	}
	limit, offset := pageParams(req.Params.Limit, req.Params.Offset)
	users, hasNext, err := h.svc.Search(ctx, req.Params.Search, limit, offset, true)
	if errors.Is(err, app.ErrInvalidSearch) {
		return publicapi.SearchUsers400Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]publicapi.DirectoryUser, 0, len(users))
	for _, user := range users {
		entry, err := directoryResponse(user)
		if err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return publicapi.SearchUsers200JSONResponse{
		Users:   result,
		HasNext: hasNext,
	}, nil
}

func (h *handler) GetDirectoryUser(
	ctx context.Context,
	req publicapi.GetDirectoryUserRequestObject,
) (publicapi.GetDirectoryUserResponseObject, error) {
	if _, ok := userIDFromContext(ctx); !ok {
		return publicapi.GetDirectoryUser401Response{}, nil
	}
	id, err := uuid.Parse(req.Id.String())
	if err != nil || id == uuid.Nil() {
		return publicapi.GetDirectoryUser400Response{}, nil
	}
	user, err := h.svc.FindByID(ctx, id)
	if errors.Is(err, domain.ErrUserNotFound) {
		return publicapi.GetDirectoryUser404Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	response, err := directoryResponse(user)
	if err != nil {
		return nil, err
	}
	return publicapi.GetDirectoryUser200JSONResponse(response), nil
}
