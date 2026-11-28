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

func (c *Client) RegisterOwner(ctx context.Context, listID, ownerID uuid.UUID) error {
	_, err := c.api.RegisterOwner(ctx, &accessapi.RegisterOwnerRequest{
		ResourceType: shoppingListResourceType,
		ResourceId:   listID.String(),
		OwnerId:      ownerID.String(),
	})
	if err != nil {
		return fmt.Errorf("register shopping list owner: %w", err)
	}
	return nil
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

func (c *Client) ListShoppingLists(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	response, err := c.api.ListResources(ctx, &accessapi.ListResourcesRequest{
		UserId: userID.String(), ResourceType: shoppingListResourceType,
	})
	if err != nil {
		return nil, fmt.Errorf("list shopping list access: %w", err)
	}
	listIDs := make([]uuid.UUID, 0, len(response.GetGrants()))
	for _, grant := range response.GetGrants() {
		listID, err := uuid.Parse(grant.GetResourceId())
		if err != nil || listID == uuid.Nil() {
			return nil, fmt.Errorf("invalid shopping list access response")
		}
		listIDs = append(listIDs, listID)
	}
	return listIDs, nil
}
