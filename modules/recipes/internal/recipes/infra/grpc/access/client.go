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

const recipeResourceType = "recipe"

func NewClient(api accessapi.AccessServiceClient) *Client {
	return &Client{api: api}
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

func (c *Client) ListRecipes(ctx context.Context, userID uuid.UUID) (sharedaccess.ResourceRoles, error) {
	response, err := c.api.ListResources(ctx, &accessapi.ListResourcesRequest{
		UserId:       userID.String(),
		ResourceType: recipeResourceType,
	})
	if err != nil {
		return nil, fmt.Errorf("list recipe access: %w", err)
	}
	if response == nil {
		return nil, fmt.Errorf("missing recipes access response")
	}
	return sharedaccess.ParseRoles(response.GetGrants(), userID, recipeResourceType)
}
