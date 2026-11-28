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

func (c *Client) RegisterOwner(ctx context.Context, recipeID, ownerID uuid.UUID) error {
	_, err := c.api.RegisterOwner(ctx, &accessapi.RegisterOwnerRequest{
		ResourceType: "recipe",
		ResourceId:   recipeID.String(),
		OwnerId:      ownerID.String(),
	})
	if err != nil {
		return fmt.Errorf("register recipe owner: %w", err)
	}
	return nil
}
