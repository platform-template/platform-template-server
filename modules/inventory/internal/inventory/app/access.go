package app

import (
	"context"
	"fmt"
	"uuid"

	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/mysql"
)

func (s *Service) ListAccessibleInventories(ctx context.Context, userID uuid.UUID) ([]*domain.Inventory, error) {
	if userID == uuid.Nil() {
		return nil, domain.ErrInvalidInventory
	}
	if s.access == nil {
		return s.ListOwnedInventories(ctx, userID)
	}

	ids, err := s.access.ListInventories(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list inventory access: %w", err)
	}
	if len(ids) == 0 {
		return []*domain.Inventory{}, nil
	}

	var inventories []*domain.Inventory
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		var err error
		inventories, err = p.Inventory(ctx).ListByIDs(ids)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list accessible inventories: %w", err)
	}
	return inventories, nil
}

func (s *Service) CanViewInventory(ctx context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	return s.checkInventoryAccess(ctx, userID, inventoryID, false)
}

func (s *Service) CanEditInventory(ctx context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	return s.checkInventoryAccess(ctx, userID, inventoryID, true)
}

func (s *Service) checkInventoryAccess(
	ctx context.Context,
	userID, inventoryID uuid.UUID,
	edit bool,
) (bool, error) {
	if userID == uuid.Nil() || inventoryID == uuid.Nil() {
		return false, nil
	}
	if s.access == nil {
		return s.IsInventoryOwner(ctx, userID, inventoryID)
	}

	var allowed bool
	var err error
	if edit {
		allowed, err = s.access.CanEditInventory(ctx, userID, inventoryID)
	} else {
		allowed, err = s.access.CanViewInventory(ctx, userID, inventoryID)
	}
	if err != nil {
		return false, fmt.Errorf("check inventory access: %w", err)
	}
	return allowed, nil
}
