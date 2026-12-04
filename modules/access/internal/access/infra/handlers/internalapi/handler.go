package internalapi

import (
	"context"
	"time"
	"uuid"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	accessinternalapi "access/api/server/internalapi"
	"access/internal/access/app"
	"access/internal/access/domain"
)

type handler struct {
	svc *app.Service
	accessinternalapi.UnimplementedAccessServiceServer
}

func NewHandler(svc *app.Service) accessinternalapi.AccessServiceServer {
	return &handler{
		svc: svc,
	}
}

func (h handler) Check(
	ctx context.Context,
	req *accessinternalapi.CheckRequest,
) (*accessinternalapi.CheckResponse, error) {
	resource, userID, err := parseResource(req.GetResourceType(), req.GetResourceId(), req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid access check")
	}
	role, err := domain.NewRole(req.GetRequiredRole())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid required role")
	}
	allowed, err := h.svc.Check(ctx, userID, resource, role)
	if err != nil {
		return nil, applicationError(err)
	}
	return &accessinternalapi.CheckResponse{Allowed: allowed}, nil
}

func (h handler) ListResources(
	ctx context.Context,
	req *accessinternalapi.ListResourcesRequest,
) (*accessinternalapi.ListResourcesResponse, error) {
	userID, err := parseUserID(req.GetUserId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid user ID")
	}
	resourceType, err := domain.NewResourceType(req.GetResourceType())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid resource type")
	}
	grants, err := h.svc.ListResources(ctx, userID, resourceType)
	if err != nil {
		return nil, applicationError(err)
	}
	response := &accessinternalapi.ListResourcesResponse{
		Grants: make([]*accessinternalapi.ResourceGrant, 0, len(grants)),
	}
	for _, grant := range grants {
		resource := grant.Resource()
		response.Grants = append(response.Grants, &accessinternalapi.ResourceGrant{
			ResourceType: string(resource.Type),
			ResourceId:   resource.ID.String(),
			UserId:       grant.UserID().String(),
			Role:         string(grant.Role()),
			GrantedBy:    grant.GrantedBy().String(),
			GrantedAt:    grant.GrantedAt().Format(time.RFC3339Nano),
		})
	}
	return response, nil
}

func parseResource(rawType, rawResourceID, rawUserID string) (domain.Resource, uuid.UUID, error) {
	resourceType, err := domain.NewResourceType(rawType)
	if err != nil {
		return domain.Resource{}, uuid.Nil(), err
	}
	resourceID, err := uuid.Parse(rawResourceID)
	if err != nil {
		return domain.Resource{}, uuid.Nil(), err
	}
	resource, err := domain.NewResource(resourceType, resourceID)
	if err != nil {
		return domain.Resource{}, uuid.Nil(), err
	}
	userID, err := parseUserID(rawUserID)
	if err != nil {
		return domain.Resource{}, uuid.Nil(), err
	}
	return resource, userID, nil
}

func parseUserID(raw string) (uuid.UUID, error) {
	userID, err := uuid.Parse(raw)
	if err != nil || userID == uuid.Nil() {
		return uuid.Nil(), domain.ErrInvalidGrant
	}
	return userID, nil
}

func applicationError(err error) error {
	if err == domain.ErrAccessDenied {
		return status.Error(codes.PermissionDenied, "access denied")
	}
	if err == domain.ErrInvalidGrant ||
		err == domain.ErrInvalidRole ||
		err == domain.ErrInvalidResourceID ||
		err == domain.ErrInvalidResourceType {
		return status.Error(codes.InvalidArgument, "invalid access operation")
	}
	return status.Error(codes.Internal, "access operation failed")
}
