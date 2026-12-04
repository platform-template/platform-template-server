package internalapi

import (
	"context"
	"uuid"

	shoppinginternalapi "shopping/api/server/internalapi"
	"shopping/internal/shopping/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/logging"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (h handler) CheckShoppingListAccess(
	ctx context.Context,
	req *shoppinginternalapi.CheckShoppingListAccessRequest,
) (*shoppinginternalapi.CheckShoppingListAccessResponse, error) {
	user, err := uuid.Parse(req.GetUserId())
	if err != nil || user == uuid.Nil() {
		return nil, status.Error(codes.InvalidArgument, "invalid user ID")
	}
	list, err := uuid.Parse(req.GetListId())
	if err != nil || list == uuid.Nil() {
		return nil, status.Error(codes.InvalidArgument, "invalid list ID")
	}
	role, err := domain.NewRole(req.GetRequiredRole())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid required role")
	}
	allowed, err := h.svc.Check(ctx, user, list, role)
	if err != nil {
		h.logger.ErrorContext(ctx, "check shopping list access failed", logging.Error(err))
		return nil, status.Error(codes.Internal, "check shopping list access failed")
	}
	return &shoppinginternalapi.CheckShoppingListAccessResponse{Allowed: allowed}, nil
}
