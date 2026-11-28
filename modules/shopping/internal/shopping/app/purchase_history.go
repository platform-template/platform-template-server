package app

import (
	"context"
	"fmt"
	"uuid"

	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/mysql"
)

func (s *Service) ListPurchases(ctx context.Context, actor, listID, demandID uuid.UUID) ([]domain.PurchaseData, error) {
	if actor == uuid.Nil() || listID == uuid.Nil() || demandID == uuid.Nil() {
		return nil, domain.ErrInvalidDemand
	}
	if err := s.checkShoppingListViewer(ctx, actor, listID); err != nil {
		return nil, err
	}
	var purchases []domain.PurchaseData
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		list, err := s.getList(ctx, p, actor, listID)
		if err != nil {
			return err
		}
		if list == nil {
			return domain.ErrListNotFound
		}
		demand, err := p.Demand(ctx).Get(listID, demandID)
		if err != nil {
			return err
		}
		if demand == nil {
			return domain.ErrInvalidDemand
		}
		purchases, err = p.Purchase(ctx).List(listID, demandID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list demand purchases: %w", err)
	}
	return purchases, nil
}
