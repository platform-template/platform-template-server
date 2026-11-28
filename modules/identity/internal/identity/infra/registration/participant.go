package registration

import (
	"context"
	"fmt"
	"uuid"

	"github.com/distributed-programming-2026/lib/transaction/xa"

	"identity/internal/identity/app"
	"identity/internal/identity/domain"
	"identity/internal/identity/infra/mysql"
	"identity/internal/identity/infra/mysql/repository"
)

var _ app.RegistrationParticipant = (*Service)(nil)

const registrationBranch = "identity"

type Service struct {
	resource xa.Resource
}

func NewService(resource xa.Resource) *Service {
	return &Service{resource: resource}
}

func (s *Service) Prepare(
	ctx context.Context,
	transactionID uuid.UUID,
	userID uuid.UUID,
	firstName string,
	lastName string,
	middleName *string,
	loginSnapshot string,
	email string,
) error {
	xid := xa.XID{
		TransactionID: transactionID,
		Branch:        registrationBranch,
	}

	err := s.resource.Prepare(ctx, xid, func(ctx context.Context, executor xa.Executor) error {
		client := mysql.NewXAClient(executor)
		repo := repository.NewIdentityRepository(ctx, client)
		svc := domain.NewIdentityService(repo)

		if err := svc.CreateWithID(
			userID,
			firstName,
			lastName,
			middleName,
			loginSnapshot,
			email,
		); err != nil {
			return err
		}

		return xa.RecordCommitReceipt(ctx, executor, xid)
	})
	if err != nil {
		return fmt.Errorf("identity: prepare registration: %w", err)
	}

	return nil
}

func (s *Service) Commit(ctx context.Context, transactionID uuid.UUID) error {
	xid := xa.XID{
		TransactionID: transactionID,
		Branch:        registrationBranch,
	}

	if err := s.resource.Commit(ctx, xid); err != nil {
		return fmt.Errorf("identity: commit registration: %w", err)
	}

	return nil
}

func (s *Service) Rollback(ctx context.Context, transactionID uuid.UUID) error {
	xid := xa.XID{
		TransactionID: transactionID,
		Branch:        registrationBranch,
	}

	if err := s.resource.Rollback(ctx, xid); err != nil {
		return fmt.Errorf("identity: rollback registration: %w", err)
	}

	return nil
}
