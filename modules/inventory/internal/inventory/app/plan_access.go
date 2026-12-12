package app

import (
	"context"

	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/mysql"
)

func (s *Service) ApplyPlanAccess(ctx context.Context, snapshot domain.PlanAccessSnapshot) error {
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		return p.Grant(ctx).ApplyPlanAccess(snapshot)
	})
}
