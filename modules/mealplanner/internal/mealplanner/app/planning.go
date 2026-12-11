package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
	CheckEditors(context.Context, uuid.UUID, []uuid.UUID) error
}
type ShoppingAccess interface {
	CheckEditor(context.Context, uuid.UUID, uuid.UUID) error
	EnsureWeeklyList(context.Context, uuid.UUID, uuid.UUID, string) (uuid.UUID, error)
}
type RecipeSnapshots interface {
	Snapshot(context.Context, uuid.UUID, uuid.UUID, int64) (domain.RecipeSnapshot, error)
}
type PlanningDependencies struct {
	Inventory InventoryAccess
	Shopping  ShoppingAccess
	Recipes   RecipeSnapshots
}

func NewPlanningService(unitService *Service, deps PlanningDependencies) *Service {
	return &Service{
		unit:              unitService.unit,
		dispatcherFactory: unitService.dispatcherFactory,
		planning:          &deps,
		users:             unitService.users,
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
	item, settings, err := s.prepareAuthorizedItem(ctx, owner, input)
	if err != nil {
		return nil, err
	}
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		plan, err := s.getPlan(ctx, provider, owner, input.PlanID, domain.Editor)
		if err != nil {
			return err
		}
		if plan == nil {
			return domain.ErrPlanNotFound
		}
		if !samePlanSettings(plan, settings) {
			return domain.ErrConcurrentUpdate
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
			map[string]string{
				auditPlanIDKey:   data.PlanID.String(),
				auditRevisionKey: data.Revision.String(),
			},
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

// A calendar week is identified by its Monday in the plan's fixed time zone.
func weekStart(scheduledAt time.Time, zone string) (string, error) {
	if scheduledAt.IsZero() {
		return "", domain.ErrInvalidItem
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return "", fmt.Errorf("load plan time zone: %w", err)
	}
	local := scheduledAt.In(location)
	offset := (int(local.Weekday()) + 6) % 7
	return local.AddDate(0, 0, -offset).Format(time.DateOnly), nil
}

func samePlanSettings(a, b *domain.Plan) bool {
	return a != nil && b != nil && a.TimeZone() == b.TimeZone() && slices.Equal(a.InventoryIDs(), b.InventoryIDs())
}

func (s *Service) planningPlan(ctx context.Context, actor, planID uuid.UUID) (*domain.Plan, error) {
	var plan *domain.Plan
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		var err error
		plan, err = s.getPlan(ctx, p, actor, planID, domain.Editor)
		if err != nil {
			return err
		}
		if plan == nil {
			return domain.ErrPlanNotFound
		}
		return nil
	})
	return plan, err
}

func (s *Service) prepareAuthorizedItem(
	ctx context.Context,
	owner uuid.UUID,
	input ScheduleInput,
) (*domain.Item, *domain.Plan, error) {
	if s.planning == nil || s.planning.Inventory == nil || s.planning.Shopping == nil || s.planning.Recipes == nil {
		return nil, nil, errors.New("planning dependencies are not configured")
	}
	if input.ScheduledAt.IsZero() {
		return nil, nil, domain.ErrInvalidItem
	}
	plan, err := s.planningPlan(ctx, owner, input.PlanID)
	if err != nil {
		return nil, nil, err
	}
	automatic := len(plan.InventoryIDs()) > 0
	if automatic {
		if len(input.InventoryIDs) != 0 || input.ShoppingListID != uuid.Nil() {
			return nil, nil, domain.ErrInvalidItem
		}
		input.InventoryIDs = plan.InventoryIDs()
	} else if len(input.InventoryIDs) == 0 || input.ShoppingListID == uuid.Nil() {
		// Old plans remain readable and legacy clients may still submit explicit links.
		return nil, nil, domain.ErrInvalidItem
	}
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.planning.Inventory.CheckEditors(checkCtx, owner, input.InventoryIDs); err != nil {
		return nil, nil, fmt.Errorf("check inventories: %w", err)
	}
	if !automatic {
		if err := s.planning.Shopping.CheckEditor(checkCtx, owner, input.ShoppingListID); err != nil {
			return nil, nil, fmt.Errorf("check shopping list: %w", err)
		}
	}
	data, err := s.prepareItemData(checkCtx, owner, input)
	if err != nil {
		return nil, nil, err
	}
	if automatic {
		week, err := weekStart(input.ScheduledAt, plan.TimeZone())
		if err != nil {
			return nil, nil, err
		}
		data.ShoppingListID, err = s.planning.Shopping.EnsureWeeklyList(checkCtx, owner, plan.ID(), week)
		if err != nil {
			return nil, nil, fmt.Errorf("ensure weekly shopping list: %w", err)
		}
	}
	item, err := domain.NewItem(data)
	return item, plan, err
}

func (s *Service) prepareItemData(ctx context.Context, owner uuid.UUID, input ScheduleInput) (domain.ItemData, error) {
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
			return domain.ItemData{}, domain.ErrInvalidItem
		}
		snapshot, err := s.planning.Recipes.Snapshot(ctx, owner, input.RecipeID, input.Servings)
		if err != nil {
			return domain.ItemData{}, fmt.Errorf("fetch recipe snapshot: %w", err)
		}
		if snapshot.RecipeID != input.RecipeID || snapshot.Servings != input.Servings {
			return domain.ItemData{}, domain.ErrInvalidItem
		}
		data.RecipeID = snapshot.RecipeID
		data.RecipeName = snapshot.Name
		data.RecipeDescription = snapshot.Description
		data.RecipeInstructions = snapshot.Instructions
		data.Servings = snapshot.Servings

		for _, ingredient := range snapshot.Ingredients {
			if !jsonnumber.SafeNonnegative(ingredient.Quantity) {
				return domain.ItemData{}, domain.ErrInvalidItem
			}
		}
		data.Ingredients = snapshot.Ingredients
	case domain.Product:
		if input.RecipeID != uuid.Nil() || input.Servings != 0 || !domain.ValidQuantity(input.Quantity) {
			return domain.ItemData{}, domain.ErrInvalidItem
		}
		if err := s.planning.Inventory.ValidateProduct(ctx, input.ProductID); err != nil {
			return domain.ItemData{}, fmt.Errorf("validate product: %w", err)
		}
		data.Ingredients = []domain.Ingredient{
			{
				ProductID: input.ProductID,
				Quantity:  input.Quantity,
			},
		}
	default:
		return domain.ItemData{}, domain.ErrInvalidItem
	}
	return data, nil
}
