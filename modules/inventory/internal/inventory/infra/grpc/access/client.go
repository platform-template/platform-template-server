package access

import (
	"context"
	"fmt"
	"uuid"

	accessapi "access/api/server/internalapi"
)

const inventoryResourceType = "inventory"

type Client struct {
	api accessapi.AccessServiceClient
}

func NewClient(api accessapi.AccessServiceClient) *Client {
	return &Client{api: api}
}

func (c *Client) RegisterOwner(ctx context.Context, inventoryID, ownerID uuid.UUID) error {
	_, err := c.api.RegisterOwner(ctx, &accessapi.RegisterOwnerRequest{
		ResourceType: inventoryResourceType,
		ResourceId:   inventoryID.String(),
		OwnerId:      ownerID.String(),
	})
	if err != nil {
		return fmt.Errorf("register inventory owner: %w", err)
	}
	return nil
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

func (c *Client) ListInventories(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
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

	ids := make([]uuid.UUID, 0, len(response.GetGrants()))
	for _, grant := range response.GetGrants() {
		id, err := uuid.Parse(grant.GetResourceId())
		if err != nil || id == uuid.Nil() || grant.GetUserId() != userID.String() ||
			grant.GetResourceType() != inventoryResourceType {
			return nil, fmt.Errorf("invalid inventory access response")
		}
		switch grant.GetRole() {
		case "owner", "editor", "viewer":
			ids = append(ids, id)
		default:
			return nil, fmt.Errorf("invalid inventory access role")
		}
	}
	return ids, nil
}
