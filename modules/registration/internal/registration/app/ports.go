package app

import (
	"context"
	"uuid"
)

type RegistrationIdentityClient interface {
	Prepare(
		ctx context.Context,
		transactionID uuid.UUID,
		userID uuid.UUID,
		firstName, lastName, middleName, login, email string,
	) error

	Commit(ctx context.Context, transactionID uuid.UUID) error
	Rollback(ctx context.Context, transactionID uuid.UUID) error
}

type RegistrationAuthParticipant interface {
	Prepare(
		ctx context.Context,
		transactionID, userID uuid.UUID,
		login, password string,
	) error

	Commit(ctx context.Context, transactionID uuid.UUID) error
	Rollback(ctx context.Context, transactionID uuid.UUID) error
}
