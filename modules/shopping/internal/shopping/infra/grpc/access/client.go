package access

import (
	"context"
	"fmt"
	"uuid"

	accessapi "access/api/server/internalapi"

	sharedaccess "github.com/distributed-programming-2026/lib/access"
)

type Client struct {
	api accessapi.AccessServiceClient
}

const shoppingListResourceType = "shopping_list"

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

func (c *Client) CanEditShoppingList(ctx context.Context, userID, listID uuid.UUID) (bool, error) {
	return c.checkShoppingList(ctx, userID, listID, "editor")
}

func (c *Client) CanViewShoppingList(ctx context.Context, userID, listID uuid.UUID) (bool, error) {
	return c.checkShoppingList(ctx, userID, listID, "viewer")
}

func (c *Client) checkShoppingList(ctx context.Context, userID, listID uuid.UUID, role string) (bool, error) {
	response, err := c.api.Check(ctx, &accessapi.CheckRequest{
		ResourceType: shoppingListResourceType,
		ResourceId:   listID.String(),
		UserId:       userID.String(),
		RequiredRole: role,
	})
	if err != nil {
		return false, fmt.Errorf("check shopping list access: %w", err)
	}
	return response.GetAllowed(), nil
}

func (c *Client) ListShoppingLists(ctx context.Context, userID uuid.UUID) (sharedaccess.ResourceRoles, error) {
	response, err := c.api.ListResources(ctx, &accessapi.ListResourcesRequest{
		UserId: userID.String(), ResourceType: shoppingListResourceType,
	})
	if err != nil {
		return nil, fmt.Errorf("list shopping list access: %w", err)
	}
	if response == nil {
		return nil, fmt.Errorf("missing shopping access response")
	}
	return sharedaccess.ParseRoles(response.GetGrants(), userID, shoppingListResourceType)
}
