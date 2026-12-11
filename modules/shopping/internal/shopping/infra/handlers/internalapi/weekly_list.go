package internalapi

import (
	"context"
	"errors"
	"uuid"

	shoppinginternalapi "shopping/api/server/internalapi"
	"shopping/internal/shopping/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/logging"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (h handler) EnsureWeeklyList(
	ctx context.Context,
	req *shoppinginternalapi.EnsureWeeklyListRequest,
) (*shoppinginternalapi.EnsureWeeklyListResponse, error) {
	actor, err := uuid.Parse(req.GetUserId())
	if err != nil || actor == uuid.Nil() {
		return nil, status.Error(codes.InvalidArgument, "invalid user ID")
	}
	plan, err := uuid.Parse(req.GetPlanId())
	if err != nil || plan == uuid.Nil() {
		return nil, status.Error(codes.InvalidArgument, "invalid plan ID")
	}

	listID, err := h.svc.GetOrCreateWeeklyList(ctx, actor, plan, req.GetWeekStart())
	switch {
	case err == nil:
		return &shoppinginternalapi.EnsureWeeklyListResponse{
			ListId: listID.String(),
		}, nil
	case errors.Is(err, domain.ErrInvalidList):
		return nil, status.Error(codes.InvalidArgument, "invalid week start")
	case errors.Is(err, domain.ErrAccessDenied):
		return nil, status.Error(codes.PermissionDenied, "weekly shopping list requires editor access")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nil, status.FromContextError(err).Err()
	default:
		h.logger.ErrorContext(ctx, "ensure weekly shopping list failed", logging.Error(err))
		return nil, status.Error(codes.Internal, "ensure weekly shopping list failed")
	}
}
