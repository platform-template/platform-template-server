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

func (c *Client) RegisterOwner(ctx context.Context, inventoryID, ownerID uuid.UUID) error {
	_, err := c.api.RegisterOwner(ctx, &accessapi.RegisterOwnerRequest{
		ResourceType: "inventory",
		ResourceId:   inventoryID.String(),
		OwnerId:      ownerID.String(),
	})
	if err != nil {
		return fmt.Errorf("register inventory owner: %w", err)
	}
	return nil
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
