package internalapi

import (
	"context"
	"errors"
	"time"
	"uuid"

	api "authz/api/server/internalapi"
	"authz/internal/authz/domain"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type entitlementService interface {
	GrantEntitlement(
		context.Context,
		uuid.UUID,
		uuid.UUID,
		[]string,
		time.Time,
	) error
	RevokeEntitlement(context.Context, uuid.UUID, uuid.UUID) error
}

type entitlementHandler struct {
	api.UnimplementedEntitlementServiceServer
	svc entitlementService
}

func NewEntitlementHandler(
	svc entitlementService,
) api.EntitlementServiceServer {
	return &entitlementHandler{svc: svc}
}

func (h *entitlementHandler) Grant(
	ctx context.Context,
	req *api.GrantEntitlementRequest,
) (*api.EntitlementResponse, error) {
	user, err := parseID(req.GetUserId())
	if err != nil {
		return nil, err
	}
	source, err := parseID(req.GetSourceId())
	if err != nil {
		return nil, err
	}
	expiration, err := time.Parse(time.RFC3339Nano, req.GetExpiresAt())
	if err != nil {
		return nil, status.Error(
			codes.InvalidArgument,
			"invalid expiration",
		)
	}
	if err := h.svc.GrantEntitlement(
		ctx,
		user,
		source,
		req.GetModuleKeys(),
		expiration,
	); err != nil {
		return nil, entitlementError(err)
	}
	return &api.EntitlementResponse{}, nil
}

func (h *entitlementHandler) Revoke(
	ctx context.Context,
	req *api.RevokeEntitlementRequest,
) (*api.EntitlementResponse, error) {
	user, err := parseID(req.GetUserId())
	if err != nil {
		return nil, err
	}
	source, err := parseID(req.GetSourceId())
	if err != nil {
		return nil, err
	}
	if err := h.svc.RevokeEntitlement(ctx, user, source); err != nil {
		return nil, entitlementError(err)
	}
	return &api.EntitlementResponse{}, nil
}

func entitlementError(err error) error {
	switch {
	case errors.Is(err, domain.ErrEntitlementConflict):
		return status.Error(
			codes.FailedPrecondition,
			"entitlement conflict",
		)
	case errors.Is(err, domain.ErrInvalidUserID),
		errors.Is(err, domain.ErrInvalidModuleKey):
		return status.Error(codes.InvalidArgument, "invalid entitlement")
	default:
		return status.Error(codes.Internal, "entitlement operation failed")
	}
}
