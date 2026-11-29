package inventory

import (
	"context"
	"fmt"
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
