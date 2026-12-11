package shopping

import (
	"context"
	"fmt"
	"mealplanner/internal/mealplanner/domain"
	"uuid"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	shoppingapi "shopping/api/server/internalapi"
)

var ErrListNotAccessible = domain.ErrResourceAccessDenied

type Client struct {
	api shoppingapi.ShoppingServiceClient
}

func NewClient(api shoppingapi.ShoppingServiceClient) *Client {
	return &Client{
		api: api,
	}
}
func (c *Client) CheckEditor(ctx context.Context, userID, listID uuid.UUID) error {
	if userID == uuid.Nil() || listID == uuid.Nil() {
		return ErrListNotAccessible
	}
	response, err := c.api.CheckShoppingListAccess(
		ctx,
		&shoppingapi.CheckShoppingListAccessRequest{
			UserId:       userID.String(),
			ListId:       listID.String(),
			RequiredRole: "editor",
		},
	)
	if err != nil {
		return fmt.Errorf("check shopping list ownership: %w", err)
	}
	if response == nil || !response.GetAllowed() {
		return ErrListNotAccessible
	}
	return nil
}

func (c *Client) EnsureWeeklyList(ctx context.Context, userID, planID uuid.UUID, week string) (uuid.UUID, error) {
	response, err := c.api.EnsureWeeklyList(ctx, &shoppingapi.EnsureWeeklyListRequest{
		UserId:    userID.String(),
		PlanId:    planID.String(),
		WeekStart: week,
	})
	if status.Code(err) == codes.PermissionDenied {
		return uuid.Nil(), ErrListNotAccessible
	}
	if status.Code(err) == codes.InvalidArgument {
		return uuid.Nil(), domain.ErrInvalidItem
	}
	if err != nil {
		return uuid.Nil(), fmt.Errorf("ensure weekly shopping list: %w", err)
	}
	if response == nil {
		return uuid.Nil(), fmt.Errorf("missing weekly shopping list response")
	}
	id, err := uuid.Parse(response.GetListId())
	if err != nil || id == uuid.Nil() {
		return uuid.Nil(), fmt.Errorf("invalid weekly shopping list identifier")
	}
	return id, nil
}
