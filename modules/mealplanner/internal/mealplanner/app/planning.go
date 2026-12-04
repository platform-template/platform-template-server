package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"uuid"

	auditevents "audit/api/events"
	mealplannerevents "mealplanner/api/events"
	"mealplanner/internal/mealplanner/domain"
	"mealplanner/internal/mealplanner/infra/mysql"

	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"
)

type InventoryAccess interface {
	ValidateProduct(context.Context, uuid.UUID) error
}
type ResourceAccess interface {
	CheckResources(context.Context, uuid.UUID, string, []uuid.UUID, string) error
}
type RecipeSnapshots interface {
	Snapshot(context.Context, uuid.UUID, uuid.UUID, int64) (domain.RecipeSnapshot, error)
}
type PlanningDependencies struct {
	Inventory InventoryAccess
	Access    ResourceAccess
	Recipes   RecipeSnapshots
}

func NewPlanningService(unitService *Service, deps PlanningDependencies) *Service {
	return &Service{
		unit:              unitService.unit,
		dispatcherFactory: unitService.dispatcherFactory,
		planning:          &deps,
		planAccess:        unitService.planAccess,
	}
}

type ScheduleInput struct {
	PlanID         uuid.UUID
	ShoppingListID uuid.UUID
	InventoryIDs   []uuid.UUID
	ScheduledAt    time.Time
	Kind           domain.ItemKind
	RecipeID       uuid.UUID
	Servings       int64
	ProductID      uuid.UUID
	Quantity       int64
}

func (s *Service) Schedule(ctx context.Context, owner uuid.UUID, input ScheduleInput) (*domain.Item, error) {
	item, err := s.prepareAuthorizedItem(ctx, owner, input)
	if err != nil {
		return nil, err
	}
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		plan, err := s.getPlan(ctx, provider, owner, input.PlanID)
		if err != nil {
			return err
		}
		if plan == nil {
			return domain.ErrPlanNotFound
		}
		if err := provider.Item(ctx).Create(item); err != nil {
			return err
		}
		if s.dispatcherFactory == nil {
			return errors.New("event dispatcher is not configured")
		}
		data := item.Data()
		event := &mealplannerevents.MealPlanningRequested{
			PlanId:         data.PlanID.String(),
			ItemId:         data.ID.String(),
			Revision:       data.Revision.String(),
			ActorId:        owner.String(),
			ShoppingListId: data.ShoppingListID.String(),
		}
		for _, id := range data.InventoryIDs {
			event.InventoryIds = append(event.InventoryIds, id.String())
		}
		for _, ingredient := range data.Ingredients {
			event.Ingredients = append(
				event.Ingredients,
				&mealplannerevents.MealIngredient{
					ProductId: ingredient.ProductID.String(),
					Quantity:  ingredient.Quantity,
				},
			)
		}
		dispatcher := s.dispatcherFactory.NewDispatcher(ctx)
		if err := dispatcher.Dispatch(event); err != nil {
			return err
		}
		metadata, err := json.Marshal(
			map[string]string{auditPlanIDKey: data.PlanID.String(), auditRevisionKey: data.Revision.String()},
		)
		if err != nil {
			return err
		}
		return dispatcher.Dispatch(
			&auditevents.AuditRecordRequested{
				ActorId:      owner.String(),
				Action:       "meal_item.planning_requested",
				TargetType:   auditMealItemTarget,
				TargetId:     data.ID.String(),
				MetadataJson: metadata,
			},
		)
	})
	if err != nil {
		return nil, fmt.Errorf("schedule meal item: %w", err)
	}
	return item, nil
}

func (s *Service) prepareAuthorizedItem(
	ctx context.Context,
	owner uuid.UUID,
	input ScheduleInput,
) (*domain.Item, error) {
	if s.planning == nil || s.planning.Inventory == nil || s.planning.Access == nil || s.planning.Recipes == nil {
		return nil, errors.New("planning dependencies are not configured")
	}
	if err := s.checkMealPlanAccess(ctx, owner, input.PlanID, true); err != nil {
		return nil, err
	}
	if _, err := s.GetPlan(ctx, owner, input.PlanID); err != nil {
		return nil, err
	}
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.planning.Access.CheckResources(checkCtx, owner, "inventory", input.InventoryIDs, "editor"); err != nil {
		return nil, fmt.Errorf("check inventories: %w", err)
	}
	if err := s.planning.Access.CheckResources(
		checkCtx, owner, "shopping_list", []uuid.UUID{input.ShoppingListID}, "editor",
	); err != nil {
		return nil, fmt.Errorf("check shopping list: %w", err)
	}
	return s.prepareItem(checkCtx, owner, input)
}

func (s *Service) prepareItem(ctx context.Context, owner uuid.UUID, input ScheduleInput) (*domain.Item, error) {
	data := domain.ItemData{
		ID:             uuid.New(),
		PlanID:         input.PlanID,
		Kind:           input.Kind,
		ScheduledAt:    input.ScheduledAt,
		InventoryIDs:   input.InventoryIDs,
		ShoppingListID: input.ShoppingListID,
		Revision:       uuid.New(),
	}
	switch input.Kind {
	case domain.Dish:
		if input.ProductID != uuid.Nil() || input.Quantity != 0 || !domain.ValidServings(input.Servings) {
			return nil, domain.ErrInvalidItem
		}
		snapshot, err := s.planning.Recipes.Snapshot(ctx, owner, input.RecipeID, input.Servings)
		if err != nil {
			return nil, fmt.Errorf("fetch recipe snapshot: %w", err)
		}
		if snapshot.RecipeID != input.RecipeID || snapshot.Servings != input.Servings {
			return nil, domain.ErrInvalidItem
		}
		data.RecipeID = snapshot.RecipeID
		data.RecipeName = snapshot.Name
		data.RecipeDescription = snapshot.Description
		data.RecipeInstructions = snapshot.Instructions
		data.Servings = snapshot.Servings
		// Reject an unrepresentable legacy recipe before persisting an item or dispatching a Saga.
		for _, ingredient := range snapshot.Ingredients {
			if !jsonnumber.SafeNonnegative(ingredient.Quantity) {
				return nil, domain.ErrInvalidItem
			}
		}
		data.Ingredients = snapshot.Ingredients
	case domain.Product:
		if input.RecipeID != uuid.Nil() || input.Servings != 0 || !domain.ValidQuantity(input.Quantity) {
			return nil, domain.ErrInvalidItem
		}
		if err := s.planning.Inventory.ValidateProduct(ctx, input.ProductID); err != nil {
			return nil, fmt.Errorf("validate product: %w", err)
		}
		data.Ingredients = []domain.Ingredient{{ProductID: input.ProductID, Quantity: input.Quantity}}
	default:
		return nil, domain.ErrInvalidItem
	}
	return domain.NewItem(data)
}
