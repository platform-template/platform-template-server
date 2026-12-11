package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	"identity/internal/identity/domain"
	"identity/internal/identity/infra/mysql"
)

type Service struct {
	unit uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
}

func NewService(unit uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]) *Service {
	return &Service{
		unit: unit,
	}
}

func (s *Service) CreateWithID(
	ctx context.Context,
	userID uuid.UUID,
	firstName string,
	lastName string,
	middleName *string,
	loginSnapshot string,
	email string,
) error {
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		svc := domain.NewIdentityService(provider.Identity(ctx))
		return svc.CreateWithID(userID, firstName, lastName, middleName, loginSnapshot, email)
	})
	if err != nil {
		return fmt.Errorf("identity: create user: %w", err)
	}

	return nil
}

func (s *Service) FindByLoginSnapshot(ctx context.Context, loginSnapshot string) (uuid.UUID, error) {
	var userID uuid.UUID

	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		svc := domain.NewIdentityService(provider.Identity(ctx))

		user, err := svc.FindByLoginSnapshot(loginSnapshot)
		if err != nil {
			return err
		}

		userID = user.Data().ID
		return nil
	})
	if err != nil {
		return uuid.Nil(), fmt.Errorf("identity: find user by login: %w", err)
	}

	return userID, nil
}

func (s *Service) FindByID(ctx context.Context, userID uuid.UUID) (*domain.User, error) {
	var user *domain.User

	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		var err error
		user, err = domain.NewIdentityService(provider.Identity(ctx)).FindByID(userID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("identity: find user by ID: %w", err)
	}

	return user, nil
}

func (s *Service) Update(
	ctx context.Context,
	userID uuid.UUID,
	firstName,
	lastName string,
	middleName *string,
	email string,
) (*domain.User, error) {
	var user *domain.User

	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		var err error
		user, err = domain.NewIdentityService(provider.Identity(ctx)).Update(
			userID,
			firstName,
			lastName,
			middleName,
			email,
		)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("identity: update user: %w", err)
	}

	return user, nil
}

var ErrInvalidSearch = errors.New("invalid user search")

func (s *Service) Search(
	ctx context.Context,
	search string,
	limit, offset int,
	directory bool,
) ([]*domain.User, bool, error) {
	search = strings.TrimSpace(search)
	if limit < 1 || limit > 100 || offset < 0 || offset > 2147483647 ||
		utf8.RuneCountInString(search) > 255 || (directory && utf8.RuneCountInString(search) < 3) {
		return nil, false, ErrInvalidSearch
	}
	var users []*domain.User
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		var err error
		users, err = provider.Directory(ctx).Search(search, limit+1, offset, directory)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	hasNext := len(users) > limit
	if hasNext {
		users = users[:limit]
	}
	return users, hasNext, nil
}
