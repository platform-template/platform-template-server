package app

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	mealplannerevents "mealplanner/api/events"
	"mealplanner/internal/mealplanner/domain"
	"mealplanner/internal/mealplanner/infra/mysql"
)

type PurchaseConfirmation struct {
	ActorID, PlanID, ItemID, Revision, ShoppingListID uuid.UUID
	OperationID                                       uuid.UUID
}

func (s *Service) RetryAfterPurchase(ctx context.Context, input PurchaseConfirmation) error {
	if input.ActorID == uuid.Nil() || input.PlanID == uuid.Nil() || input.ItemID == uuid.Nil() ||
		input.Revision == uuid.Nil() || input.ShoppingListID == uuid.Nil() {
		return domain.ErrInvalidItem
	}
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		plan, err := p.Plan(ctx).GetByID(input.PlanID)
		if err != nil {
			return err
		}
		if plan == nil {
			return domain.ErrPlanNotFound
		}
		item, version, err := p.Item(ctx).GetForUpdate(input.PlanID, input.ItemID)
		if err != nil {
			return err
		}
		if item == nil {
			return domain.ErrInvalidItem
		}
		return s.retryLoadedItem(ctx, p, item, version, input)
	})
}

func (s *Service) retryLoadedItem(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	item *domain.Item,
	version uint64,
	input PurchaseConfirmation,
) error {
	data := item.Data()
	if !matchesPurchase(data, input) {
		if input.OperationID == uuid.Nil() {
			return nil
		}
		return s.skipPurchaseAllocation(ctx, input)
	}
	if input.OperationID == uuid.Nil() && (data.WeekStart != "" || data.State == domain.Ready) {
		return nil
	}
	if data.WeekStart != "" && data.ShoppingListID == uuid.Nil() {
		// StockReplenished may arrive before the binding event from Shopping.
		changed, err := item.BindShoppingList(data.WeekStart, input.ShoppingListID)
		if err != nil {
			return err
		}
		if changed {
			if err := p.Item(ctx).Update(item, version); err != nil {
				return err
			}
		}
	}
	if s.dispatcherFactory == nil {
		return errors.New("event dispatcher is not configured")
	}
	return s.dispatchPlanningRequest(ctx, input.ActorID, item, true, input.OperationID)
}

func matchesPurchase(data domain.ItemData, input PurchaseConfirmation) bool {
	if data.Revision != input.Revision {
		return false
	}
	if data.ShoppingListID != input.ShoppingListID &&
		(data.WeekStart == "" || data.ShoppingListID != uuid.Nil()) {
		return false
	}
	return data.State == domain.Missing || data.State == domain.Planning || data.State == domain.Ready
}

func (s *Service) skipPurchaseAllocation(ctx context.Context, input PurchaseConfirmation) error {
	if s.dispatcherFactory == nil {
		return errors.New("event dispatcher is not configured")
	}
	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(&mealplannerevents.MealPlanningRequested{
		PlanId:                      input.PlanID.String(),
		ItemId:                      input.ItemID.String(),
		Revision:                    input.Revision.String(),
		ActorId:                     input.ActorID.String(),
		ShoppingListId:              input.ShoppingListID.String(),
		ExtendReservation:           true,
		ReplenishmentOperationId:    input.OperationID.String(),
		SkipReplenishmentAllocation: true,
	})
}

func (s *Service) dispatchPlanning(ctx context.Context, actor uuid.UUID, item *domain.Item, extend bool) error {
	return s.dispatchPlanningRequest(ctx, actor, item, extend, uuid.Nil())
}

func (s *Service) dispatchPlanningRequest(
	ctx context.Context,
	actor uuid.UUID,
	item *domain.Item,
	extend bool,
	operationID uuid.UUID,
) error {
	data := item.Data()
	request := &mealplannerevents.MealPlanningRequested{
		PlanId:            data.PlanID.String(),
		ItemId:            data.ID.String(),
		Revision:          data.Revision.String(),
		ActorId:           actor.String(),
		ShoppingListId:    data.EventShoppingListID(),
		WeekStart:         data.WeekStart,
		ExtendReservation: extend,
	}
	if operationID != uuid.Nil() {
		request.ShoppingListId = data.ShoppingListID.String()
		request.ReplenishmentOperationId = operationID.String()
	}
	for _, id := range data.InventoryIDs {
		request.InventoryIds = append(request.InventoryIds, id.String())
	}
	for _, ingredient := range data.Ingredients {
		request.Ingredients = append(
			request.Ingredients,
			&mealplannerevents.MealIngredient{
				ProductId: ingredient.ProductID.String(),
				Quantity:  ingredient.Quantity,
			},
		)
	}
	if err := s.dispatcherFactory.NewDispatcher(ctx).Dispatch(request); err != nil {
		return fmt.Errorf("dispatch retry planning: %w", err)
	}
	return nil
}
