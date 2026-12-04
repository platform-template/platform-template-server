package identity

import (
	"context"
	"fmt"
	"time"
	"uuid"

	identityapi "identity/api/server/internalapi"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Client struct {
	api identityapi.IdentityServiceClient
}

func NewClient(api identityapi.IdentityServiceClient) *Client {
	return &Client{api: api}
}

func (c *Client) UserExists(ctx context.Context, userID uuid.UUID) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	response, err := c.api.GetUserByID(ctx, &identityapi.GetUserByIDRequest{UserId: userID.String()})
	if status.Code(err) == codes.NotFound {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get user by ID: %w", err)
	}
	if response == nil || response.GetUserId() != userID.String() {
		return false, fmt.Errorf("identity returned an invalid user")
	}
	return true, nil
}
