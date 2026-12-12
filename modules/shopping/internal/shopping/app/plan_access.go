package app

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/mysql"
)

func (s *Service) ApplyPlanAccess(ctx context.Context, snapshot domain.PlanAccessSnapshot) error {
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		return p.Grant(ctx).ApplyPlanAccess(snapshot)
	})
}

func (s *Service) refreshPlanAccess(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	planID, actorID uuid.UUID,
) error {
	if s.planAccess == nil {
		return errors.New("meal plan access reader is not configured")
	}
	rpcCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	snapshot, err := s.planAccess.GetPlanAccess(rpcCtx, planID)
	if err != nil {
		return fmt.Errorf("read current meal plan access: %w", err)
	}
	if snapshot.PlanID != planID {
		return domain.ErrInvalidGrant
	}
	repo := p.Grant(ctx)
	if err := repo.ApplyPlanAccess(snapshot); err != nil {
		return err
	}
	role, err := repo.PlanRole(planID, actorID)
	if err != nil {
		return err
	}
	if !role.Allows(domain.Editor) {
		return domain.ErrAccessDenied
	}
	return nil
}
