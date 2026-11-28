package app

import (
	"context"
	"time"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	domainevent "github.com/distributed-programming-2026/lib/event"

	"access/internal/access/domain"
	"access/internal/access/infra/mysql"
)

type DispatcherFactory interface {
	NewDispatcher(ctx context.Context) domainevent.Dispatcher
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
}

func NewService(
	unit uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider],
	dispatcherFactory DispatcherFactory,
) *Service {
	return &Service{
		unit:              unit,
		dispatcherFactory: dispatcherFactory,
	}
}

func (s *Service) Echo(ctx context.Context, body string) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		svc := domain.NewEchoService(
			provider.Echo(ctx),
			s.dispatcherFactory.NewDispatcher(ctx),
		)

		var err error
		id, err = svc.Echo(body)
		return err
	})
	if err != nil {
		return uuid.Nil(), err
	}
	return id, nil
}

type ResourceAccess struct {
	Resource domain.Resource
	UserID   uuid.UUID
	Role     domain.Role
}

func (s *Service) RegisterOwner(ctx context.Context, resource domain.Resource, ownerID uuid.UUID) error {
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		grants, err := provider.Grant(ctx).LockByResource(resource)
		if err != nil {
			return err
		}
		if len(grants) != 0 {
			if len(grants) == 1 && grants[0].UserID() == ownerID && grants[0].Role() == domain.Owner {
				return nil
			}
			return domain.ErrInvalidGrant
		}
		grant, err := domain.NewGrant(resource, ownerID, domain.Owner, ownerID, time.Now())
		if err != nil {
			return err
		}
		return provider.Grant(ctx).Create(grant)
	})
}

func (s *Service) Grant(ctx context.Context, actorID uuid.UUID, input ResourceAccess) error {
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		grants, err := provider.Grant(ctx).LockByResource(input.Resource)
		if err != nil {
			return err
		}
		actor, target, owners := findGrants(grants, actorID, input.UserID)
		if actor == nil || actor.Role() != domain.Owner {
			return domain.ErrAccessDenied
		}
		if target == nil {
			grant, err := domain.NewGrant(input.Resource, input.UserID, input.Role, actorID, time.Now())
			if err != nil {
				return err
			}
			return provider.Grant(ctx).Create(grant)
		}
		if err := target.ChangeRole(actorID, input.Role, owners); err != nil {
			return err
		}
		return provider.Grant(ctx).Update(target)
	})
}

func (s *Service) Revoke(ctx context.Context, actorID uuid.UUID, resource domain.Resource, userID uuid.UUID) error {
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		grants, err := provider.Grant(ctx).LockByResource(resource)
		if err != nil {
			return err
		}
		actor, target, owners := findGrants(grants, actorID, userID)
		if actor == nil || actor.Role() != domain.Owner {
			return domain.ErrAccessDenied
		}
		if target == nil {
			return nil
		}
		if err := target.Remove(actorID, owners); err != nil {
			return err
		}
		return provider.Grant(ctx).Delete(resource, userID)
	})
}

func (s *Service) Check(
	ctx context.Context,
	userID uuid.UUID,
	resource domain.Resource,
	role domain.Role,
) (bool, error) {
	var allowed bool
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		grant, err := provider.Grant(ctx).Get(resource, userID)
		if err != nil {
			return err
		}
		allowed = grant != nil && grant.Role().Allows(role)
		return nil
	})
	return allowed, err
}

func (s *Service) ListResources(
	ctx context.Context,
	userID uuid.UUID,
	resourceType domain.ResourceType,
) ([]*domain.Grant, error) {
	if userID == uuid.Nil() {
		return nil, domain.ErrInvalidGrant
	}
	if _, err := domain.NewResourceType(string(resourceType)); err != nil {
		return nil, err
	}
	var grants []*domain.Grant
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		var err error
		grants, err = provider.Grant(ctx).ListByUser(userID, resourceType)
		return err
	})
	return grants, err
}

func (s *Service) ListMembers(
	ctx context.Context,
	actorID uuid.UUID,
	resource domain.Resource,
) ([]*domain.Grant, error) {
	var grants []*domain.Grant
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		actor, err := provider.Grant(ctx).Get(resource, actorID)
		if err != nil {
			return err
		}
		if actor == nil || !actor.Role().Allows(domain.Viewer) {
			return domain.ErrAccessDenied
		}
		grants, err = provider.Grant(ctx).ListByResource(resource)
		return err
	})
	return grants, err
}

func findGrants(grants []*domain.Grant, actorID, targetID uuid.UUID) (actor, target *domain.Grant, owners int64) {
	for _, grant := range grants {
		if grant.UserID() == actorID {
			actor = grant
		}
		if grant.UserID() == targetID {
			target = grant
		}
		if grant.Role() == domain.Owner {
			owners++
		}
	}
	return actor, target, owners
}
