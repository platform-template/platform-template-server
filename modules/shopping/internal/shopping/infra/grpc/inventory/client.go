package inventory

import (
	"context"
	"fmt"
	"time"
	"uuid"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	inventoryapi "inventory/api/server/internalapi"
)

type Client struct {
	client inventoryapi.InventoryServiceClient
}

func NewClient(client inventoryapi.InventoryServiceClient) *Client { return &Client{client: client} }
func (c *Client) ProductExists(ctx context.Context, productID uuid.UUID) (bool, error) {
	if productID == uuid.Nil() {
		return false, nil
	}
	response, err := c.client.GetProduct(ctx, &inventoryapi.GetProductRequest{ProductId: productID.String()})
	if status.Code(err) == codes.NotFound {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get product: %w", err)
	}
	if response == nil || response.GetId() != productID.String() {
		return false, fmt.Errorf("invalid catalog product response")
	}
	return true, nil
}

func (c *Client) CanEditInventory(ctx context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	if userID == uuid.Nil() || inventoryID == uuid.Nil() {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	response, err := c.client.CheckInventoryAccess(ctx, &inventoryapi.CheckInventoryAccessRequest{
		UserId:       userID.String(),
		InventoryId:  inventoryID.String(),
		RequiredRole: "editor",
	})
	if err != nil {
		return false, fmt.Errorf("check inventory access: %w", err)
	}
	if response == nil {
		return false, fmt.Errorf("invalid inventory access response")
	}
	return response.GetAllowed(), nil
}
