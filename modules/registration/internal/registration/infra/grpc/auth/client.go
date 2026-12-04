package auth

import (
	"context"
	"fmt"
	"uuid"

	api "auth/api/server/internalapi"
	"registration/internal/registration/app"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Client struct {
	client api.RegistrationParticipantServiceClient
}

var _ app.RegistrationAuthParticipant = (*Client)(nil)

func NewClient(conn grpc.ClientConnInterface) *Client {
	return &Client{client: api.NewRegistrationParticipantServiceClient(conn)}
}

func (c *Client) Prepare(ctx context.Context, transactionID, userID uuid.UUID, login, password string) error {
	_, err := c.client.PrepareRegistration(ctx, &api.PrepareRegistrationRequest{
		TransactionId: transactionID.String(),
		UserId:        userID.String(),
		Login:         login,
		Password:      password,
	})
	switch status.Code(err) {
	case codes.OK:
		return nil
	case codes.AlreadyExists:
		return fmt.Errorf("auth: prepare registration: %w", app.ErrLoginAlreadyExists)
	case codes.InvalidArgument:
		return fmt.Errorf("auth: prepare registration: %w", app.ErrInvalidUserData)
	default:
		return fmt.Errorf("auth: prepare registration: %w", err)
	}
}

func (c *Client) Commit(ctx context.Context, transactionID uuid.UUID) error {
	_, err := c.client.CommitRegistration(ctx, &api.RegistrationTransactionRequest{
		TransactionId: transactionID.String(),
	})
	if err != nil {
		return fmt.Errorf("auth: commit registration: %w", err)
	}
	return nil
}

func (c *Client) Rollback(ctx context.Context, transactionID uuid.UUID) error {
	_, err := c.client.RollbackRegistration(ctx, &api.RegistrationTransactionRequest{
		TransactionId: transactionID.String(),
	})
	if err != nil {
		return fmt.Errorf("auth: rollback registration: %w", err)
	}
	return nil
}
