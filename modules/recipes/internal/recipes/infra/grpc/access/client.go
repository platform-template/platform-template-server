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

const recipeResourceType = "recipe"

func NewClient(api accessapi.AccessServiceClient) *Client {
	return &Client{api: api}
}

func (c *Client) RegisterOwner(ctx context.Context, recipeID, ownerID uuid.UUID) error {
	_, err := c.api.RegisterOwner(ctx, &accessapi.RegisterOwnerRequest{
		ResourceType: recipeResourceType,
		ResourceId:   recipeID.String(),
		OwnerId:      ownerID.String(),
	})
	if err != nil {
		return fmt.Errorf("register recipe owner: %w", err)
	}
	return nil
}

func (c *Client) CanViewRecipe(ctx context.Context, userID, recipeID uuid.UUID) (bool, error) {
	return c.check(ctx, userID, recipeID, "viewer")
}

func (c *Client) CanEditRecipe(ctx context.Context, userID, recipeID uuid.UUID) (bool, error) {
	return c.check(ctx, userID, recipeID, "editor")
}

func (c *Client) check(ctx context.Context, userID, recipeID uuid.UUID, role string) (bool, error) {
	response, err := c.api.Check(ctx, &accessapi.CheckRequest{
		ResourceType: recipeResourceType,
		ResourceId:   recipeID.String(),
		UserId:       userID.String(),
		RequiredRole: role,
	})
	if err != nil {
		return false, fmt.Errorf("check recipe access: %w", err)
	}
	return response.GetAllowed(), nil
}

func (c *Client) ListRecipes(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	response, err := c.api.ListResources(ctx, &accessapi.ListResourcesRequest{
		UserId:       userID.String(),
		ResourceType: recipeResourceType,
	})
	if err != nil {
		return nil, fmt.Errorf("list recipe access: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(response.GetGrants()))
	for _, grant := range response.GetGrants() {
		id, err := uuid.Parse(grant.GetResourceId())
		if err != nil || id == uuid.Nil() {
			return nil, fmt.Errorf("invalid recipe access response")
		}
		ids = append(ids, id)
	}
	return ids, nil
}
