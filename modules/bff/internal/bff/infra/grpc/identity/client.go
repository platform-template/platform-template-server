package identity

import (
	"context"
	"uuid"

	"bff/internal/bff/app"
	identityapi "identity/api/server/internalapi"
)

type Client struct {
	client identityapi.IdentityServiceClient
}

func NewClient(client identityapi.IdentityServiceClient) *Client {
	return &Client{client: client}
}

func (c *Client) Get(ctx context.Context, id uuid.UUID) (app.Profile, error) {
	response, err := c.client.GetUserByID(ctx, &identityapi.GetUserByIDRequest{UserId: id.String()})
	if err != nil {
		return app.Profile{}, app.ErrUnavailable
	}
	if response.GetUserId() != id.String() {
		return app.Profile{}, app.ErrUnavailable
	}
	return app.Profile{
		UserID:     id,
		FirstName:  response.GetFirstName(),
		LastName:   response.GetLastName(),
		MiddleName: response.GetMiddleName(),
		Login:      response.GetLogin(),
		Email:      response.GetEmail(),
	}, nil
}
