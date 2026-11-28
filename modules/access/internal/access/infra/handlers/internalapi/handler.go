package internalapi

import (
	"context"
	"log/slog"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/logging"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	accessinternalapi "access/api/server/internalapi"
	"access/internal/access/app"
	"access/internal/access/domain"
)

type handler struct {
	svc    *app.Service
	logger *slog.Logger
	accessinternalapi.UnimplementedAccessServiceServer
}

func NewHandler(svc *app.Service, logger *slog.Logger) accessinternalapi.AccessServiceServer {
	return &handler{
		svc:    svc,
		logger: logger,
	}
}

func (h handler) RegisterOwner(
	ctx context.Context,
	req *accessinternalapi.RegisterOwnerRequest,
) (*accessinternalapi.RegisterOwnerResponse, error) {
	resource, ownerID, err := parseResource(req.GetResourceType(), req.GetResourceId(), req.GetOwnerId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid resource owner")
	}
	if err := h.svc.RegisterOwner(ctx, resource, ownerID); err != nil {
		return nil, applicationError(err)
	}
	return &accessinternalapi.RegisterOwnerResponse{}, nil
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
	userID, err := uuid.Parse(rawUserID)
	if err != nil || userID == uuid.Nil() {
		return domain.Resource{}, uuid.Nil(), domain.ErrInvalidGrant
	}
	return resource, userID, nil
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

func (h handler) Echo(
	ctx context.Context,
	req *accessinternalapi.EchoRequest,
) (*accessinternalapi.EchoResponse, error) {
	id, err := h.svc.Echo(ctx, req.Body)
	if err != nil {
		h.logger.ErrorContext(ctx, "echo failed", logging.Error(err))
		return nil, status.Error(codes.Internal, "echo failed")
	}

	return &accessinternalapi.EchoResponse{
		OperationID: id.String(),
	}, nil
}
