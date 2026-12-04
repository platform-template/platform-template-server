package app

import (
	"context"
	"uuid"
)

type SessionClient interface {
	Create(ctx context.Context, userID uuid.UUID) (string, error)
	Resolve(ctx context.Context, token string) (uuid.UUID, error)
	RevokeSession(ctx context.Context, token string) error
	RevokeOthersByUserID(ctx context.Context, userID uuid.UUID, token string) error
}

type RegistrationAuthParticipant interface {
	Prepare(ctx context.Context, transactionID, userID uuid.UUID, login, password string) error
	Commit(ctx context.Context, transactionID uuid.UUID) error
	Rollback(ctx context.Context, transactionID uuid.UUID) error
}
