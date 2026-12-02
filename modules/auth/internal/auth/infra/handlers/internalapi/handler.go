package internalapi

import (
	"context"
	"errors"
	"log/slog"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/logging"
	"github.com/distributed-programming-2026/lib/transaction/xa"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	api "auth/api/server/internalapi"
	"auth/internal/auth/app"
	"auth/internal/auth/domain"
)

type handler struct {
	api.UnimplementedRegistrationParticipantServiceServer

	participant app.RegistrationAuthParticipant
	logger      *slog.Logger
}

func NewHandler(
	participant app.RegistrationAuthParticipant,
	logger *slog.Logger,
) api.RegistrationParticipantServiceServer {
	return &handler{participant: participant, logger: logger}
}

func (h *handler) PrepareRegistration(
	ctx context.Context,
	req *api.PrepareRegistrationRequest,
) (*api.RegistrationTransactionResponse, error) {
	transactionID, err := parseID(req.GetTransactionId())
	if err != nil {
		return nil, err
	}
	userID, err := parseID(req.GetUserId())
	if err != nil {
		return nil, err
	}

	err = h.participant.Prepare(ctx, transactionID, userID, req.GetLogin(), req.GetPassword())
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrCredentialAlreadyExists):
			return nil, status.Error(codes.AlreadyExists, "login already exists")
		case errors.Is(err, domain.ErrInvalidPassword),
			errors.Is(err, domain.ErrInvalidUserID),
			errors.Is(err, domain.ErrInvalidLogin):
			return nil, status.Error(codes.InvalidArgument, "invalid credentials data")
		default:
			return nil, h.registrationError(ctx, "prepare", err)
		}
	}
	return &api.RegistrationTransactionResponse{}, nil
}

func (h *handler) CommitRegistration(
	ctx context.Context,
	req *api.RegistrationTransactionRequest,
) (*api.RegistrationTransactionResponse, error) {
	transactionID, err := parseID(req.GetTransactionId())
	if err != nil {
		return nil, err
	}
	if err := h.participant.Commit(ctx, transactionID); err != nil {
		return nil, h.registrationError(ctx, "commit", err)
	}
	return &api.RegistrationTransactionResponse{}, nil
}

func (h *handler) RollbackRegistration(
	ctx context.Context,
	req *api.RegistrationTransactionRequest,
) (*api.RegistrationTransactionResponse, error) {
	transactionID, err := parseID(req.GetTransactionId())
	if err != nil {
		return nil, err
	}
	if err := h.participant.Rollback(ctx, transactionID); err != nil {
		return nil, h.registrationError(ctx, "rollback", err)
	}
	return &api.RegistrationTransactionResponse{}, nil
}

func parseID(value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil() {
		return uuid.Nil(), status.Error(codes.InvalidArgument, "expected non-nil UUID")
	}
	return id, nil
}

func (h *handler) registrationError(ctx context.Context, operation string, err error) error {
	h.logger.ErrorContext(
		ctx,
		"registration participant failed",
		slog.String("operation", operation),
		logging.Error(err),
	)
	switch {
	case errors.Is(err, xa.ErrOutcomeUnknown):
		return status.Error(codes.Unknown, "XA transaction outcome unknown; reconciliation required")
	case errors.Is(err, xa.ErrBranchAborted), errors.Is(err, xa.ErrBranchCommitted):
		return status.Error(codes.FailedPrecondition, "XA branch state conflict")
	default:
		return status.Error(codes.Internal, "registration participant failed")
	}
}
