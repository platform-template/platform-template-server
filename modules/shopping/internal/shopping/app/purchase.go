package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"uuid"

	auditevents "audit/api/events"
	shoppingevents "shopping/api/events"
	"shopping/internal/shopping/domain"

	"shopping/internal/shopping/infra/mysql"

	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"
)

func (s *Service) CreateManualDemand(
	ctx context.Context,
	owner, listID, productID uuid.UUID,
	quantity int64,
) (*domain.Demand, error) {
	if err := s.requireListEditor(ctx, owner, listID); err != nil {
		return nil, err
	}
	if s.products == nil {
		return nil, errors.New("inventory product checker is not configured")
	}
	exists, err := s.products.ProductExists(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("check product: %w", err)
	}
	if !exists {
		return nil, domain.ErrInvalidDemand
	}
	demand, err := domain.NewDemand(
		domain.DemandData{ID: uuid.New(), ListID: listID, ProductID: productID, Required: quantity},
	)
	if err != nil {
		return nil, err
	}
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		list, err := s.getList(ctx, p, owner, listID, domain.Editor)
		if err != nil {
			return err
		}
		if list == nil {
			return domain.ErrListNotFound
		}
		if err := p.Demand(ctx).CreateManual(demand); err != nil {
			return err
		}
		return s.recordDemandAudit(ctx, owner, demand, "shopping_demand.created")
	})
	if err != nil {
		return nil, fmt.Errorf("create manual demand: %w", err)
	}
	return demand, nil
}

func (s *Service) ListDemands(ctx context.Context, owner, listID uuid.UUID) ([]*domain.Demand, error) {
	var demands []*domain.Demand
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		list, err := s.getList(ctx, p, owner, listID, domain.Viewer)
		if err != nil {
			return err
		}
		if list == nil {
			return domain.ErrListNotFound
		}
		demands, err = p.Demand(ctx).List(listID)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list shopping demands: %w", err)
	}
	return demands, nil
}

func (s *Service) UpdateManualDemand(
	ctx context.Context,
	owner, listID, demandID uuid.UUID,
	quantity int64,
) error {
	if owner == uuid.Nil() || listID == uuid.Nil() || demandID == uuid.Nil() || quantity <= 0 {
		return domain.ErrInvalidDemand
	}
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		list, err := s.getList(ctx, p, owner, listID, domain.Editor)
		if err != nil {
			return err
		}
		if list == nil {
			return domain.ErrListNotFound
		}
		demand, err := p.Demand(ctx).Lock(listID, demandID)
		if err != nil {
			return err
		}
		if demand == nil {
			return domain.ErrInvalidDemand
		}
		previousQuantity := demand.Data().Required
		if err := demand.ChangeManualQuantity(quantity); err != nil {
			return err
		}
		if previousQuantity == quantity {
			return nil
		}
		if err := p.Demand(ctx).Update(demand); err != nil {
			return err
		}
		return s.recordDemandAudit(ctx, owner, demand, "shopping_demand.updated")
	})
}

func (s *Service) DeleteManualDemand(
	ctx context.Context,
	owner, listID, demandID uuid.UUID,
) error {
	if owner == uuid.Nil() || listID == uuid.Nil() || demandID == uuid.Nil() {
		return domain.ErrInvalidDemand
	}
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		list, err := s.getList(ctx, p, owner, listID, domain.Editor)
		if err != nil {
			return err
		}
		if list == nil {
			return domain.ErrListNotFound
		}
		demand, err := p.Demand(ctx).Lock(listID, demandID)
		if err != nil {
			return err
		}
		if demand == nil {
			return domain.ErrInvalidDemand
		}
		if demand.Data().Cancelled {
			return nil
		}
		if err := demand.RemoveManual(); err != nil {
			return err
		}
		if err := p.Demand(ctx).Update(demand); err != nil {
			return err
		}
		return s.recordDemandAudit(ctx, owner, demand, "shopping_demand.deleted")
	})
}

func (s *Service) ConfirmPurchase(
	ctx context.Context,
	owner, listID, purchaseID, demandID, inventoryID uuid.UUID,
	quantity int64,
) error {
	if err := validatePurchaseInput(owner, listID, purchaseID, demandID, inventoryID, quantity); err != nil {
		return err
	}
	if err := s.requireListEditor(ctx, owner, listID); err != nil {
		return err
	}
	if s.inventoryAccess == nil {
		return errors.New("inventory access checker is not configured")
	}
	allowed, err := s.inventoryAccess.CanEditInventory(ctx, owner, inventoryID)
	if err != nil {
		return fmt.Errorf("check inventory access: %w", err)
	}
	if !allowed {
		return domain.ErrInventoryAccess
	}
	var purchase *domain.Purchase
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		list, err := s.getList(ctx, p, owner, listID, domain.Editor)
		if err != nil {
			return err
		}
		if list == nil {
			return domain.ErrListNotFound
		}
		demand, err := p.Demand(ctx).Lock(listID, demandID)
		if err != nil {
			return err
		}
		if demand == nil {
			return domain.ErrInvalidDemand
		}
		allocationExpected := demand.Data().Source != nil
		data := domain.PurchaseData{
			AllocationExpected: &allocationExpected,
			ID:                 purchaseID,
			DemandID:           demandID,
			ProductID:          demand.Data().ProductID,
			InventoryID:        inventoryID,
			Quantity:           quantity,
		}
		purchase, err = domain.NewPurchase(data)
		if err != nil {
			return err
		}
		created, err := p.Purchase(ctx).Create(listID, purchase)
		if err != nil || !created {
			return err
		}
		// The insert is part of this transaction. Exact legacy replays have already
		// returned above; reject a new oversized purchase and roll back its insert.
		if !validNewPurchase(demand.Data(), quantity) {
			return domain.ErrInvalidPurchase
		}
		changed, err := demand.ApplyPurchase(purchase)
		if err != nil || !changed {
			return err
		}
		if err := p.Demand(ctx).Update(demand); err != nil {
			return err
		}
		return s.dispatchPurchaseConfirmed(ctx, owner, listID, data, demand)
	})
	if err != nil {
		return fmt.Errorf("confirm purchase: %w", err)
	}
	return nil
}

func (s *Service) dispatchPurchaseConfirmed(
	ctx context.Context, owner, listID uuid.UUID, data domain.PurchaseData, demand *domain.Demand,
) error {
	if s.dispatcherFactory == nil {
		return errors.New("event dispatcher is not configured")
	}
	dispatcher := s.dispatcherFactory.NewDispatcher(ctx)
	event := &shoppingevents.PurchaseConfirmed{
		PurchaseId:     data.ID.String(),
		ShoppingListId: listID.String(),
		DemandId:       data.DemandID.String(),
		ProductId:      data.ProductID.String(),
		InventoryId:    data.InventoryID.String(),
		Quantity:       data.Quantity,
		ActorId:        owner.String(),
	}
	if source := demand.Data().Source; source != nil {
		event.MealPlanId = source.MealPlanID.String()
		event.MealItemId = source.MealItemID.String()
		event.Revision = source.Revision.String()
	}
	if err := dispatcher.Dispatch(event); err != nil {
		return err
	}
	return s.recordDemandAudit(ctx, owner, demand, "shopping_purchase.confirmed")
}

// Reserve headroom for both the purchased total and the latest known shortage.
// The next automatic allocation may keep the same shortage, so its historical
// required total must still be representable. This applies only to new commands;
// processing already accepted events retains the domain's int64 range.
func validNewPurchase(data domain.DemandData, quantity int64) bool {
	if !domain.ValidQuantity(quantity) || !jsonnumber.SafeNonnegative(data.Purchased, data.Required) {
		return false
	}
	headroom := jsonnumber.MaxSafeInteger - data.Purchased
	if quantity > headroom {
		return false
	}
	if data.Source != nil && !data.Cancelled && data.AllocationShortage != nil {
		return *data.AllocationShortage <= headroom-quantity
	}
	return true
}

func validatePurchaseInput(
	owner, listID, purchaseID, demandID, inventoryID uuid.UUID,
	quantity int64,
) error {
	if owner == uuid.Nil() || listID == uuid.Nil() || purchaseID == uuid.Nil() ||
		demandID == uuid.Nil() || inventoryID == uuid.Nil() || quantity <= 0 {
		return domain.ErrInvalidPurchase
	}
	return nil
}

// Check before cross-service calls, then recheck under the parent lock in the write transaction.
func (s *Service) requireListEditor(ctx context.Context, actorID, listID uuid.UUID) error {
	allowed, err := s.Check(ctx, actorID, listID, domain.Editor)
	if err != nil {
		return err
	}
	if !allowed {
		return domain.ErrListNotFound
	}
	return nil
}

func (s *Service) getList(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	ownerID, listID uuid.UUID,
	role domain.Role,
) (*domain.List, error) {
	grants, err := lockMembers(ctx, p, listID)
	if errors.Is(err, domain.ErrAccessDenied) {
		return nil, domain.ErrListNotFound
	}
	if err != nil {
		return nil, err
	}
	member, _, _ := findGrants(grants, ownerID, uuid.Nil())
	if member == nil || !member.Role().Allows(role) {
		return nil, domain.ErrListNotFound
	}
	return p.List(ctx).GetByID(listID)
}

func (s *Service) recordDemandAudit(ctx context.Context, actor uuid.UUID, demand *domain.Demand, action string) error {
	if s.dispatcherFactory == nil {
		return errors.New("event dispatcher is not configured")
	}
	data := demand.Data()
	metadata, err := json.Marshal(map[string]any{
		"listId":    data.ListID.String(),
		"productId": data.ProductID.String(),
		"required":  data.Required,
		"purchased": data.Purchased,
	})
	if err != nil {
		return err
	}
	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(&auditevents.AuditRecordRequested{
		ActorId:      actor.String(),
		Action:       action,
		TargetType:   "shopping_demand",
		TargetId:     data.ID.String(),
		MetadataJson: metadata,
	})
}
