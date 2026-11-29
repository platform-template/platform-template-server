package app

import (
	"context"
	"fmt"
	"uuid"

	sharedaccess "github.com/distributed-programming-2026/lib/access"

	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/mysql"
)

func (s *Service) ListAccessibleInventories(ctx context.Context, userID uuid.UUID) ([]*domain.Inventory, error) {
	items, _, err := s.ListAccessibleInventoriesWithRoles(ctx, userID)
	return items, err
}

func (s *Service) ListAccessibleInventoriesWithRoles(
	ctx context.Context,
	userID uuid.UUID,
) ([]*domain.Inventory, sharedaccess.ResourceRoles, error) {
	if userID == uuid.Nil() {
		return nil, nil, domain.ErrInvalidInventory
	}
	if s.access == nil {
		inventories, err := s.ListOwnedInventories(ctx, userID)
		roles := make(sharedaccess.ResourceRoles, len(inventories))
		for _, inventory := range inventories {
			roles[inventory.ID()] = "owner"
		}
		return inventories, roles, err
	}

	roles, err := s.access.ListInventories(ctx, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("list inventory access: %w", err)
	}
	if len(roles) == 0 {
		return []*domain.Inventory{}, roles, nil
	}

	var inventories []*domain.Inventory
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		var err error
		inventories, err = p.Inventory(ctx).ListByIDs(roles.IDs())
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list accessible inventories: %w", err)
	}
	return inventories, roles, nil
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
