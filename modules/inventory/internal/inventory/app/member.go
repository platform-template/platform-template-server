package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"uuid"

	auditevents "audit/api/events"
	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/mysql"
	notificationsevents "notifications/api/events"
)

func lockMembers(ctx context.Context, p *mysql.RepositoryProvider, resourceID uuid.UUID) ([]*domain.Grant, error) {
	return lockResourceMembers(ctx, p, resourceID, false)
}

func lockDirectMembers(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	resourceID uuid.UUID,
) ([]*domain.Grant, error) {
	return lockResourceMembers(ctx, p, resourceID, true)
}

func lockResourceMembers(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	resourceID uuid.UUID,
	directOnly bool,
) ([]*domain.Grant, error) {
	repo := p.Grant(ctx)
	exists, err := repo.LockResource(resourceID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, domain.ErrAccessDenied
	}
	if directOnly {
		return repo.ListByResource(resourceID)
	}
	return repo.ListEffectiveByResource(resourceID)
}

func (s *Service) createOwner(ctx context.Context, p *mysql.RepositoryProvider, resourceID, ownerID uuid.UUID) error {
	grant, err := domain.NewGrant(resourceID, ownerID, domain.Owner, ownerID, time.Now())
	if err != nil {
		return err
	}
	if err := p.Grant(ctx).Create(grant); err != nil {
		return err
	}
	return s.recordAccessChange(ctx, ownerID, "access.owner_registered", resourceID, grant)
}

func (s *Service) Grant(ctx context.Context, actorID, resourceID, userID uuid.UUID, role domain.Role) error {
	if actorID == uuid.Nil() || userID == uuid.Nil() || resourceID == uuid.Nil() {
		return domain.ErrInvalidGrant
	}
	validatedRole, err := domain.NewRole(string(role))
	if err != nil {
		return err
	}
	role = validatedRole

	allowed, err := s.Check(ctx, actorID, resourceID, domain.Owner)
	if err != nil {
		return err
	}
	if !allowed {
		return domain.ErrAccessDenied
	}
	if s.users == nil {
		return errors.New("user directory is not configured")
	}
	exists, err := s.users.UserExists(ctx, userID)
	if err != nil {
		return fmt.Errorf("check grant recipient: %w", err)
	}
	if !exists {
		return domain.ErrInvalidGrant
	}

	return s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		grants, err := lockDirectMembers(ctx, provider, resourceID)
		if err != nil {
			return err
		}
		actor, target, owners := findGrants(grants, actorID, userID)
		if actor == nil || actor.Role() != domain.Owner {
			return domain.ErrAccessDenied
		}
		if target == nil {
			grant, err := domain.NewGrant(resourceID, userID, role, actorID, time.Now())
			if err != nil {
				return err
			}
			if err := provider.Grant(ctx).Create(grant); err != nil {
				return err
			}
			return s.recordAccessChange(ctx, actorID, "access.granted", resourceID, grant)
		}
		if target.Role() == role {
			return nil
		}
		return s.changeDirectRole(ctx, provider, actorID, target, role, owners)
	})
}

func (s *Service) changeDirectRole(
	ctx context.Context,
	provider *mysql.RepositoryProvider,
	actorID uuid.UUID,
	target *domain.Grant,
	role domain.Role,
	owners int64,
) error {
	wasOwner := target.Role() == domain.Owner
	if err := target.ChangeRole(actorID, role, owners); err != nil {
		return err
	}
	repo := provider.Grant(ctx)
	if err := repo.Update(target); err != nil {
		return err
	}
	if wasOwner && role != domain.Owner {
		if err := repo.RemovePlanAuthorization(target.ResourceID(), target.UserID()); err != nil {
			return err
		}
	}
	return s.recordAccessChange(ctx, actorID, "access.role_changed", target.ResourceID(), target)
}

func (s *Service) Revoke(ctx context.Context, actorID, resourceID, userID uuid.UUID) error {
	if actorID == uuid.Nil() || resourceID == uuid.Nil() || userID == uuid.Nil() {
		return domain.ErrInvalidGrant
	}
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		grants, err := lockDirectMembers(ctx, provider, resourceID)
		if err != nil {
			return err
		}
		actor, target, owners := findGrants(grants, actorID, userID)
		if actor == nil || actor.Role() != domain.Owner {
			return domain.ErrAccessDenied
		}
		if target == nil {
			effective, err := provider.Grant(ctx).GetEffective(resourceID, userID)
			if err != nil {
				return err
			}
			if effective != nil {
				return domain.ErrInheritedGrant
			}
			return nil
		}
		if err := target.Remove(actorID, owners); err != nil {
			return err
		}
		if err := provider.Grant(ctx).Delete(resourceID, userID); err != nil {
			return err
		}
		if target.Role() == domain.Owner {
			if err := provider.Grant(ctx).RemovePlanAuthorization(resourceID, userID); err != nil {
				return err
			}
		}
		return s.recordAccessChange(ctx, actorID, "access.revoked", resourceID, target)
	})
}

func (s *Service) Check(
	ctx context.Context,
	userID uuid.UUID,
	resourceID uuid.UUID,
	role domain.Role,
) (bool, error) {
	if userID == uuid.Nil() || resourceID == uuid.Nil() {
		return false, nil
	}
	var allowed bool
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		grant, err := provider.Grant(ctx).GetEffective(resourceID, userID)
		if err != nil {
			return err
		}
		allowed = grant != nil && grant.Role().Allows(role)
		return nil
	})
	return allowed, err
}

func (s *Service) ListMembers(
	ctx context.Context,
	actorID uuid.UUID,
	resourceID uuid.UUID,
) ([]*domain.Grant, error) {
	var result []*domain.Grant
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		grants, err := lockMembers(ctx, provider, resourceID)
		if err != nil {
			return err
		}
		actor, _, _ := findGrants(grants, actorID, uuid.Nil())

		if actor == nil || !actor.Role().Allows(domain.Viewer) {
			return domain.ErrAccessDenied
		}
		result = grants
		return nil
	})
	return result, err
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
	resourceID uuid.UUID,
	grant *domain.Grant,
) error {
	if s.dispatcherFactory == nil {
		return errors.New("access event dispatcher is not configured")
	}
	metadata, err := json.Marshal(map[string]string{
		"resourceType": "inventory",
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
		TargetId:     resourceID.String(),
		MetadataJson: metadata,
	}); err != nil {
		return err
	}
	if grant.UserID() == actorID {
		return nil
	}

	idempotencyKey := uuid.New().String()
	return dispatcher.Dispatch(&notificationsevents.NotificationRequested{
		UserId:         grant.UserID().String(),
		Kind:           action,
		Title:          accessNotificationTitle(action),
		Body:           "Resource: " + resourceID.String(),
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
