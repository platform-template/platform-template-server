package integration_tests

import (
	"context"
	"testing"
	"time"
	"uuid"

	api "auth/api/server/internalapi"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

func TestRegistrationParticipantGRPC(t *testing.T) {
	_, db := newXARegistrationParticipant(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	conn, err := grpc.NewClient(testEnv.conf.GRPC.Address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	client := api.NewRegistrationParticipantServiceClient(conn)

	t.Run("commit and repeat", func(t *testing.T) {
		userID, transactionID := uuid.New(), uuid.New()
		input := &api.PrepareRegistrationRequest{
			TransactionId: transactionID.String(),
			UserId:        userID.String(),
			Login:         "grpc-commit-" + userID.String(),
			Password:      initialPassword,
		}
		transaction := &api.RegistrationTransactionRequest{TransactionId: transactionID.String()}
		_, err := client.PrepareRegistration(ctx, input)
		require.NoError(t, err)
		require.Zero(t, countCredentials(ctx, t, db, userID))

		_, err = client.CommitRegistration(ctx, transaction)
		require.NoError(t, err)
		_, err = client.CommitRegistration(ctx, transaction)
		require.NoError(t, err)
		require.Equal(t, 1, countCredentials(ctx, t, db, userID))

		_, err = client.RollbackRegistration(ctx, transaction)
		require.Equal(t, codes.FailedPrecondition, status.Code(err))

		duplicate := &api.PrepareRegistrationRequest{
			TransactionId: uuid.New().String(),
			UserId:        uuid.New().String(),
			Login:         input.Login,
			Password:      initialPassword,
		}
		_, err = client.PrepareRegistration(ctx, duplicate)
		require.Equal(t, codes.AlreadyExists, status.Code(err))
		_, err = client.RollbackRegistration(
			ctx,
			&api.RegistrationTransactionRequest{TransactionId: duplicate.TransactionId},
		)
		require.NoError(t, err)
	})

	t.Run("rollback fences late prepare", func(t *testing.T) {
		userID, transactionID := uuid.New(), uuid.New()
		transaction := &api.RegistrationTransactionRequest{TransactionId: transactionID.String()}
		_, err := client.RollbackRegistration(ctx, transaction)
		require.NoError(t, err)
		_, err = client.PrepareRegistration(ctx, &api.PrepareRegistrationRequest{
			TransactionId: transactionID.String(),
			UserId:        userID.String(),
			Login:         "grpc-abort-" + userID.String(),
			Password:      initialPassword,
		})
		require.Equal(t, codes.FailedPrecondition, status.Code(err))
		require.Zero(t, countCredentials(ctx, t, db, userID))
	})

	t.Run("invalid input", func(t *testing.T) {
		_, err := client.PrepareRegistration(ctx, &api.PrepareRegistrationRequest{
			TransactionId: uuid.New().String(),
			UserId:        uuid.Nil().String(),
		})
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	})
}
