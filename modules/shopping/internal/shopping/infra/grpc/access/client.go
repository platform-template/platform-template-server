package access

import (
	"context"
	"fmt"
	"uuid"

	accessapi "access/api/server/internalapi"
)

type Client struct {
	api accessapi.AccessServiceClient
}

func NewClient(api accessapi.AccessServiceClient) *Client {
	return &Client{api: api}
}

func (c *Client) CanEditInventory(ctx context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	response, err := c.api.Check(ctx, &accessapi.CheckRequest{
		ResourceType: "inventory",
		ResourceId:   inventoryID.String(),
		UserId:       userID.String(),
		RequiredRole: "editor",
	})
	if err != nil {
		return false, fmt.Errorf("check inventory access: %w", err)
	}
	return response.GetAllowed(), nil
}

func (c *Client) RegisterOwner(ctx context.Context, listID, ownerID uuid.UUID) error {
	_, err := c.api.RegisterOwner(ctx, &accessapi.RegisterOwnerRequest{
		ResourceType: "shopping_list",
		ResourceId:   listID.String(),
		OwnerId:      ownerID.String(),
	})
	if err != nil {
		return fmt.Errorf("register shopping list owner: %w", err)
	}
	return nil
}

func (c *Client) CanEditShoppingList(ctx context.Context, userID, listID uuid.UUID) (bool, error) {
	response, err := c.api.Check(ctx, &accessapi.CheckRequest{
		ResourceType: "shopping_list",
		ResourceId:   listID.String(),
		UserId:       userID.String(),
		RequiredRole: "editor",
	})
	if err != nil {
		return false, fmt.Errorf("check shopping list access: %w", err)
	}
	return response.GetAllowed(), nil
}
