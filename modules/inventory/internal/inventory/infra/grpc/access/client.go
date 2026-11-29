package access

import (
	"context"
	"fmt"
	"uuid"

	accessapi "access/api/server/internalapi"

	sharedaccess "github.com/distributed-programming-2026/lib/access"
)

const inventoryResourceType = "inventory"

type Client struct {
	api accessapi.AccessServiceClient
}

func NewClient(api accessapi.AccessServiceClient) *Client {
	return &Client{api: api}
}

func (c *Client) CanEditInventory(ctx context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	return c.check(ctx, userID, inventoryID, "editor")
}

func (c *Client) CanViewInventory(ctx context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	return c.check(ctx, userID, inventoryID, "viewer")
}

func (c *Client) check(ctx context.Context, userID, inventoryID uuid.UUID, role string) (bool, error) {
	response, err := c.api.Check(ctx, &accessapi.CheckRequest{
		ResourceType: inventoryResourceType,
		ResourceId:   inventoryID.String(),
		UserId:       userID.String(),
		RequiredRole: role,
	})
	if err != nil {
		return false, fmt.Errorf("check inventory access: %w", err)
	}
	if response == nil {
		return false, fmt.Errorf("missing inventory access response")
	}
	return response.GetAllowed(), nil
}

func (c *Client) ListInventories(ctx context.Context, userID uuid.UUID) (sharedaccess.ResourceRoles, error) {
	response, err := c.api.ListResources(ctx, &accessapi.ListResourcesRequest{
		UserId:       userID.String(),
		ResourceType: inventoryResourceType,
	})
	if err != nil {
		return nil, fmt.Errorf("list inventory access: %w", err)
	}
	if response == nil {
		return nil, fmt.Errorf("missing inventory access response")
	}
	return sharedaccess.ParseRoles(response.GetGrants(), userID, inventoryResourceType)
}
