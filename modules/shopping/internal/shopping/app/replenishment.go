package app

import (
	"context"
	"fmt"
	"uuid"

	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/mysql"
)

func (s *Service) ConfirmReplenishment(ctx context.Context, purchaseID uuid.UUID) error {
	if purchaseID == uuid.Nil() {
		return domain.ErrInvalidPurchase
	}
	if err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		return p.Purchase(ctx).MarkReplenished(purchaseID)
	}); err != nil {
		return fmt.Errorf("confirm replenishment: %w", err)
	}
	return nil
}
