package internalapi

import (
	"context"
	"errors"
	"uuid"

	api "mealplanner/api/server/internalapi"
	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type handler struct {
	api.UnimplementedMealPlannerServiceServer
	service *app.Service
}

func NewHandler(service *app.Service) api.MealPlannerServiceServer {
	return &handler{
		service: service,
	}
}

func (h *handler) GetPlanAccess(
	ctx context.Context,
	req *api.GetPlanAccessRequest,
) (*api.MealPlanAccessResponse, error) {
	planID, err := uuid.Parse(req.GetPlanId())
	if err != nil || planID == uuid.Nil() {
		return nil, status.Error(codes.InvalidArgument, "invalid plan ID")
	}
	access, err := h.service.GetPlanAccess(ctx, planID)
	switch {
	case err == nil:
		return &api.MealPlanAccessResponse{
			Access: access,
		}, nil
	case errors.Is(err, domain.ErrPlanNotFound), errors.Is(err, domain.ErrAccessDenied):
		return nil, status.Error(codes.NotFound, "meal plan not found")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nil, status.FromContextError(err).Err()
	default:
		return nil, status.Error(codes.Internal, "get plan access failed")
	}
}
