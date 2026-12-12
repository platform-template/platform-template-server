package shopping

import (
	"context"
	"fmt"
	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"
	"uuid"

	shoppingapi "shopping/api/server/internalapi"
)

var ErrListNotAccessible = domain.ErrResourceAccessDenied

type Client struct {
	api shoppingapi.ShoppingServiceClient
}

func NewClient(api shoppingapi.ShoppingServiceClient) *Client {
	return &Client{
		api: api,
	}
}
func (c *Client) CheckEditor(ctx context.Context, userID, listID uuid.UUID) error {
	if userID == uuid.Nil() || listID == uuid.Nil() {
		return ErrListNotAccessible
	}
	response, err := c.api.CheckShoppingListAccess(
		ctx,
		&shoppingapi.CheckShoppingListAccessRequest{
			UserId:       userID.String(),
			ListId:       listID.String(),
			RequiredRole: "editor",
		},
	)
	if err != nil {
		return fmt.Errorf("check shopping list ownership: %w", err)
	}
	if response == nil || !response.GetAllowed() {
		return ErrListNotAccessible
	}
	return nil
}

func (c *Client) ListWeeklyLists(ctx context.Context, planID uuid.UUID) ([]app.WeeklyList, error) {
	response, err := c.api.ListWeeklyLists(ctx, &shoppingapi.ListWeeklyListsRequest{
		PlanId: planID.String(),
	})
	if err != nil {
		return nil, fmt.Errorf("list linked shopping lists: %w", err)
	}
	if response == nil {
		return nil, fmt.Errorf("missing weekly list response")
	}
	lists := make([]app.WeeklyList, 0, len(response.Lists))
	for _, list := range response.Lists {
		id, err := uuid.Parse(list.GetId())
		if err != nil || id == uuid.Nil() || list.GetName() == "" {
			return nil, fmt.Errorf("invalid weekly list response")
		}
		lists = append(lists, app.WeeklyList{
			ID:   id,
			Name: list.GetName(),
		})
	}
	return lists, nil
}
