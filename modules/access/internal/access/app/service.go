package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"uuid"

	auditevents "audit/api/events"
	notificationsevents "notifications/api/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"

	domainevent "github.com/distributed-programming-2026/lib/event"

	"access/internal/access/domain"
	"access/internal/access/infra/mysql"
)

type DispatcherFactory interface {
	NewDispatcher(ctx context.Context) domainevent.Dispatcher
}

type UserDirectory interface {
	UserExists(context.Context, uuid.UUID) (bool, error)
}

type Service struct {
	unit              uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	dispatcherFactory DispatcherFactory
	users             UserDirectory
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

func NewUserCheckingService(svc *Service, users UserDirectory) *Service {
	svc.users = users
	return svc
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
	grant, err := domain.NewGrant(resource, ownerID, domain.Owner, ownerID, time.Now())
	if err != nil {
		return err
	}
	resource = grant.Resource()
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		repository := provider.Grant(ctx)
		registered, err := repository.RegisterInitialOwner(resource, ownerID)
		if err != nil || !registered {
			return err
		}
		grants, err := repository.LockByResource(resource)
		if err != nil {
			return err
		}
		// Existing grants predate the registration ledger. Preserve their current
		// state, including revocation of the original owner's access.
		if len(grants) != 0 {
			return nil
		}
		if err := repository.Create(grant); err != nil {
			return err
		}
		return s.recordAccessChange(ctx, ownerID, "access.owner_registered", resource, grant)
	})
}

func (s *Service) Grant(ctx context.Context, actorID uuid.UUID, input ResourceAccess) error {
	if actorID == uuid.Nil() || input.UserID == uuid.Nil() {
		return domain.ErrInvalidGrant
	}
	if _, err := domain.NewResource(input.Resource.Type, input.Resource.ID); err != nil {
		return err
	}
	if _, err := domain.NewRole(string(input.Role)); err != nil {
		return err
	}
	// Check the caller first; otherwise a forbidden grant would reveal user existence.
	allowed, err := s.Check(ctx, actorID, input.Resource, domain.Owner)
	if err != nil {
		return err
	}
	if !allowed {
		return domain.ErrAccessDenied
	}
	if s.users == nil {
		return errors.New("user directory is not configured")
	}
	exists, err := s.users.UserExists(ctx, input.UserID)
	if err != nil {
		return fmt.Errorf("check grant recipient: %w", err)
	}
	if !exists {
		return domain.ErrInvalidGrant
	}
	// Authorization is checked again under the resource lock.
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
			if err := provider.Grant(ctx).Create(grant); err != nil {
				return err
			}
			return s.recordAccessChange(ctx, actorID, "access.granted", input.Resource, grant)
		}
		if target.Role() == input.Role {
			return nil
		}
		if err := target.ChangeRole(actorID, input.Role, owners); err != nil {
			return err
		}
		if err := provider.Grant(ctx).Update(target); err != nil {
			return err
		}
		return s.recordAccessChange(ctx, actorID, "access.role_changed", input.Resource, target)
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
		if err := provider.Grant(ctx).Delete(resource, userID); err != nil {
			return err
		}
		return s.recordAccessChange(ctx, actorID, "access.revoked", resource, target)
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

func (s *Service) recordAccessChange(
	ctx context.Context,
	actorID uuid.UUID,
	action string,
	resource domain.Resource,
	grant *domain.Grant,
) error {
	if s.dispatcherFactory == nil {
		return errors.New("access event dispatcher is not configured")
	}
	metadata, err := json.Marshal(map[string]string{
		"resourceType": string(resource.Type),
		"memberId":     grant.UserID().String(),
		"role":         string(grant.Role()),
	})
	if err != nil {
		return err
	}
	dispatcher := s.dispatcherFactory.NewDispatcher(ctx)
	if err := dispatcher.Dispatch(&auditevents.AuditRecordRequested{
		ActorId:      actorID.String(),
		Action:       action,
		TargetType:   "resource_access",
		TargetId:     resource.ID.String(),
		MetadataJson: metadata,
	}); err != nil {
		return err
	}
	if grant.UserID() == actorID {
		return nil
	}
	// The outbox persists this key with the event; a later real change gets a new key.
	idempotencyKey := uuid.New().String()
	return dispatcher.Dispatch(&notificationsevents.NotificationRequested{
		UserId:         grant.UserID().String(),
		Kind:           action,
		Title:          accessNotificationTitle(action),
		Body:           "Resource: " + resource.ID.String(),
		IdempotencyKey: idempotencyKey,
	})
}

func accessNotificationTitle(action string) string {
	switch action {
	case "access.granted":
		return "Access granted"
	case "access.role_changed":
		return "Access role changed"
	case "access.revoked":
		return "Access revoked"
	default:
		return "Access updated"
	}
}
