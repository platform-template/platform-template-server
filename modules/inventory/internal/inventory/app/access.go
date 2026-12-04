package app

import (
	"context"
	"fmt"
	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/mysql"
	"uuid"
)

func (s *Service) ListAccessibleInventoriesWithRoles(
	ctx context.Context,
	userID uuid.UUID,
) ([]*domain.Inventory, map[uuid.UUID]string, error) {
	if userID == uuid.Nil() {
		return nil, nil, domain.ErrInvalidInventory
	}
	roles := make(map[uuid.UUID]string)
	inventories := make([]*domain.Inventory, 0)
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		grants, err := p.Grant(ctx).ListByUser(userID)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(grants))
		for _, grant := range grants {
			ids = append(ids, grant.ResourceID())
			roles[grant.ResourceID()] = string(grant.Role())
		}
		if len(ids) == 0 {
			return nil
		}
		inventories, err = p.Inventory(ctx).ListByIDs(ids)
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list accessible inventories: %w", err)
	}
	return inventories, roles, nil
}
func (s *Service) CanViewInventory(ctx context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	return s.Check(ctx, userID, inventoryID, domain.Viewer)
}
func (s *Service) CanEditInventory(ctx context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	return s.Check(ctx, userID, inventoryID, domain.Editor)
}

// Public requests must carry a verified actor. Internal callers explicitly opt in.
func requireActorAccess(ctx context.Context, p *mysql.RepositoryProvider, id uuid.UUID, role domain.Role) error {
	actor, ok := ctx.Value(actorKey{}).(uuid.UUID)
	if !ok {
		trusted, _ := ctx.Value(trustedInternalKey{}).(bool)
		if trusted {
			return nil
		}
		return domain.ErrInventoryNotFound
	}
	if actor == uuid.Nil() {
		return domain.ErrInventoryNotFound
	}
	grants, err := lockMembers(ctx, p, id)
	if err != nil {
		if err == domain.ErrAccessDenied {
			return domain.ErrInventoryNotFound
		}
		return err
	}
	member, _, _ := findGrants(grants, actor, uuid.Nil())
	if member == nil || !member.Role().Allows(role) {
		return domain.ErrInventoryNotFound
	}
	return nil
}
