package inventory

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	inventoryapi "inventory/api/server/internalapi"
	"mealplanner/internal/mealplanner/domain"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var ErrInventoryNotAccessible = domain.ErrResourceAccessDenied

type Client struct {
	api inventoryapi.InventoryServiceClient
}

func NewClient(api inventoryapi.InventoryServiceClient) *Client { return &Client{api: api} }

func (c *Client) CheckEditors(ctx context.Context, userID uuid.UUID, inventories []uuid.UUID) error {
	return c.checkAccess(ctx, userID, inventories, "editor")
}

func (c *Client) CheckOwners(ctx context.Context, userID uuid.UUID, inventories []uuid.UUID) error {
	return c.checkAccess(ctx, userID, inventories, "owner")
}

func (c *Client) checkAccess(ctx context.Context, userID uuid.UUID, inventories []uuid.UUID, role string) error {
	if userID == uuid.Nil() || len(inventories) == 0 {
		return ErrInventoryNotAccessible
	}
	for _, inventoryID := range inventories {
		if inventoryID == uuid.Nil() {
			return ErrInventoryNotAccessible
		}
		result, err := c.api.CheckInventoryAccess(
			ctx,
			&inventoryapi.CheckInventoryAccessRequest{
				UserId:       userID.String(),
				InventoryId:  inventoryID.String(),
				RequiredRole: role,
			},
		)
		if err != nil {
			return fmt.Errorf("check inventory ownership: %w", err)
		}
		if result == nil || !result.GetAllowed() {
			return ErrInventoryNotAccessible
		}
	}
	return nil
}

func (c *Client) ValidateProduct(ctx context.Context, productID uuid.UUID) error {
	if productID == uuid.Nil() {
		return domain.ErrInvalidItem
	}
	response, err := c.api.GetProduct(ctx, &inventoryapi.GetProductRequest{ProductId: productID.String()})
	if err != nil {
		if code := status.Code(err); code == codes.NotFound || code == codes.InvalidArgument {
			return fmt.Errorf("get inventory product: %w", domain.ErrInvalidItem)
		}
		return fmt.Errorf("get inventory product: %w", err)
	}
	if response == nil || response.GetId() != productID.String() {
		return errors.New("invalid product response")
	}
	return nil
}
