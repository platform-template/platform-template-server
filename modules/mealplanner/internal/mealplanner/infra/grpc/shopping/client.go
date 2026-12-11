package shopping

import (
	"context"
	"fmt"
	"mealplanner/internal/mealplanner/domain"
	"uuid"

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
