package authz

import (
	"context"
	"time"

	api "authz/api/server/internalapi"
	"subscription/internal/subscription/app"
	"subscription/internal/subscription/domain"

	"go.temporal.io/sdk/temporal"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Client struct {
	client api.EntitlementServiceClient
}

func NewClient(conn grpc.ClientConnInterface) *Client {
	return &Client{client: api.NewEntitlementServiceClient(conn)}
}

func (c *Client) Grant(ctx context.Context, input app.EntitlementInput) error {
	_, err := c.client.Grant(ctx, &api.GrantEntitlementRequest{
		UserId: input.Key.UserID.String(), SourceId: input.Key.ID.String(),
		ModuleKeys: input.Modules, ExpiresAt: input.ExpiresAt.Format(time.RFC3339Nano),
	})
	if status.Code(err) == codes.FailedPrecondition || status.Code(err) == codes.InvalidArgument {
		return temporal.NewNonRetryableApplicationError("entitlement rejected", "EntitlementRejected", err)
	}
	return err
}

func (c *Client) Revoke(ctx context.Context, key domain.Key) error {
	_, err := c.client.Revoke(ctx, &api.RevokeEntitlementRequest{
		UserId: key.UserID.String(), SourceId: key.ID.String(),
	})
	return err
}
