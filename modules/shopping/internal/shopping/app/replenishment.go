package app

import (
	"context"
	"fmt"

	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/mysql"
)

func (s *Service) ConfirmReplenishment(ctx context.Context, replenishment domain.Replenishment) error {
	if !replenishment.Valid() {
		return domain.ErrInvalidPurchase
	}
	if err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		return p.Purchase(ctx).MarkReplenished(replenishment)
	}); err != nil {
		return fmt.Errorf("confirm replenishment: %w", err)
	}
	return nil
}
