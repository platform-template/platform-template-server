package mealplanner

import (
	"context"
	"fmt"
	"uuid"

	mealplannerapi "mealplanner/api/server/internalapi"
	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/planaccess"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Client struct {
	client mealplannerapi.MealPlannerServiceClient
}

func NewClient(client mealplannerapi.MealPlannerServiceClient) *Client {
	return &Client{
		client: client,
	}
}

func (c *Client) GetPlanAccess(ctx context.Context, planID uuid.UUID) (domain.PlanAccessSnapshot, error) {
	response, err := c.client.GetPlanAccess(ctx, &mealplannerapi.GetPlanAccessRequest{
		PlanId: planID.String(),
	})
	if status.Code(err) == codes.NotFound {
		return domain.PlanAccessSnapshot{}, domain.ErrAccessDenied
	}
	if err != nil {
		return domain.PlanAccessSnapshot{}, fmt.Errorf("get meal plan access: %w", err)
	}
	return planaccess.Decode(response.GetAccess())
}
