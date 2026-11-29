package access

import (
	"context"
	"fmt"
	"uuid"

	accessapi "access/api/server/internalapi"
	"mealplanner/internal/mealplanner/domain"

	sharedaccess "github.com/distributed-programming-2026/lib/access"
)

type Client struct {
	api accessapi.AccessServiceClient
}

const mealPlanResourceType = "meal_plan"

func NewClient(api accessapi.AccessServiceClient) *Client {
	return &Client{api: api}
}

func (c *Client) CanViewMealPlan(ctx context.Context, userID, planID uuid.UUID) (bool, error) {
	return c.check(ctx, userID, planID, "viewer")
}

func (c *Client) CanEditMealPlan(ctx context.Context, userID, planID uuid.UUID) (bool, error) {
	return c.check(ctx, userID, planID, "editor")
}

func (c *Client) check(ctx context.Context, userID, planID uuid.UUID, role string) (bool, error) {
	response, err := c.api.Check(ctx, &accessapi.CheckRequest{
		ResourceType: mealPlanResourceType,
		ResourceId:   planID.String(),
		UserId:       userID.String(),
		RequiredRole: role,
	})
	if err != nil {
		return false, fmt.Errorf("check meal plan access: %w", err)
	}
	return response.GetAllowed(), nil
}

func (c *Client) ListMealPlans(ctx context.Context, userID uuid.UUID) (sharedaccess.ResourceRoles, error) {
	response, err := c.api.ListResources(ctx, &accessapi.ListResourcesRequest{
		UserId:       userID.String(),
		ResourceType: mealPlanResourceType,
	})
	if err != nil {
		return nil, fmt.Errorf("list meal plan access: %w", err)
	}
	if response == nil {
		return nil, fmt.Errorf("missing mealplanner access response")
	}
	return sharedaccess.ParseRoles(response.GetGrants(), userID, mealPlanResourceType)
}

func (c *Client) CheckResources(
	ctx context.Context,
	userID uuid.UUID,
	resourceType string,
	resourceIDs []uuid.UUID,
	requiredRole string,
) error {
	if userID == uuid.Nil() || len(resourceIDs) == 0 {
		return domain.ErrInvalidItem
	}
	for _, resourceID := range resourceIDs {
		if resourceID == uuid.Nil() {
			return domain.ErrInvalidItem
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
			return fmt.Errorf("%s: %w", resourceType, domain.ErrResourceAccessDenied)
		}
	}
	return nil
}
