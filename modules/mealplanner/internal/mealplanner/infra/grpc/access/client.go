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

func (c *Client) RegisterOwner(ctx context.Context, planID, ownerID uuid.UUID) error {
	_, err := c.api.RegisterOwner(ctx, &accessapi.RegisterOwnerRequest{
		ResourceType: "meal_plan",
		ResourceId:   planID.String(),
		OwnerId:      ownerID.String(),
	})
	if err != nil {
		return fmt.Errorf("register meal plan owner: %w", err)
	}
	return nil
}

func (c *Client) CheckResources(
	ctx context.Context,
	userID uuid.UUID,
	resourceType string,
	resourceIDs []uuid.UUID,
	requiredRole string,
) error {
	if userID == uuid.Nil() || len(resourceIDs) == 0 {
		return fmt.Errorf("invalid access check")
	}
	for _, resourceID := range resourceIDs {
		if resourceID == uuid.Nil() {
			return fmt.Errorf("invalid access check")
		}
		response, err := c.api.Check(ctx, &accessapi.CheckRequest{
			ResourceType: resourceType,
			ResourceId:   resourceID.String(),
			UserId:       userID.String(),
			RequiredRole: requiredRole,
		})
		if err != nil {
			return fmt.Errorf("check %s access: %w", resourceType, err)
		}
		if response == nil || !response.GetAllowed() {
			return fmt.Errorf("%s access denied", resourceType)
		}
	}
	return nil
}
