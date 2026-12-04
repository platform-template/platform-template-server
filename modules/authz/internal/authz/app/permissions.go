package app

import (
	"context"
	"uuid"

	"authz/internal/authz/domain"
	"authz/internal/authz/infra/mysql"
)

func (s *Service) ListOwnPermissions(
	ctx context.Context,
	userID uuid.UUID,
) (domain.Permissions, error) {
	return s.listPermissions(ctx, userID, userID, false)
}

func (s *Service) ListUserPermissions(
	ctx context.Context,
	actorID, userID uuid.UUID,
) (domain.Permissions, error) {
	return s.listPermissions(ctx, actorID, userID, true)
}

func (s *Service) listPermissions(
	ctx context.Context,
	actorID, userID uuid.UUID,
	adminOnly bool,
) (domain.Permissions, error) {
	var result domain.Permissions
	if actorID == uuid.Nil() || userID == uuid.Nil() {
		return result, domain.ErrInvalidUserID
	}
	err := s.unit.ExecuteWithRepositoryProvider(
		ctx,
		func(provider *mysql.RepositoryProvider) error {
			if adminOnly {
				if err := requireSuperuser(
					provider.SystemRole(ctx),
					actorID,
				); err != nil {
					return err
				}
			}
			superuser, err := isSuperuser(provider.SystemRole(ctx), userID)
			if err != nil {
				return err
			}
			grants, err := provider.ModuleGrant(ctx).
				FindEffectiveSources(userID)
			if err != nil {
				return err
			}
			result = domain.Permissions{
				Superuser: superuser,
				Grants:    grants,
			}
			return nil
		},
	)
	return result, err
}
