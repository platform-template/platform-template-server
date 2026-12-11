package public

import (
	"context"
	"errors"
	"uuid"

	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"

	publicapi "mealplanner/api/server/publicapi"
	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"
)

func mealItemOutput(item *domain.Item) (publicapi.MealItem, error) {
	data := item.Data()
	if !jsonnumber.SafeUnsigned(data.ReservationVersion) || !jsonnumber.SafeNonnegative(data.Servings) {
		return publicapi.MealItem{}, jsonnumber.ErrUnsafeInteger
	}
	result := publicapi.MealItem{
		Id:                 data.ID.String(),
		PlanId:             data.PlanID.String(),
		Kind:               string(data.Kind),
		ScheduledAt:        data.ScheduledAt,
		State:              string(data.State),
		Revision:           data.Revision.String(),
		ReservationVersion: data.ReservationVersion,
		InventoryIds:       make([]string, 0, len(data.InventoryIDs)),
		Ingredients:        make([]publicapi.Ingredient, 0, len(data.Ingredients)),
		Allocations:        make([]publicapi.AllocationLine, 0, len(data.Allocations)),
	}
	if data.ShoppingListID != uuid.Nil() {
		listID := data.ShoppingListID.String()
		result.ShoppingListId = &listID
	}
	if data.Kind == domain.Dish {
		recipeID := data.RecipeID.String()
		result.RecipeId = &recipeID
		result.RecipeName = &data.RecipeName
		result.RecipeDescription = &data.RecipeDescription
		result.RecipeInstructions = &data.RecipeInstructions
		result.Servings = &data.Servings
	}
	for _, id := range data.InventoryIDs {
		result.InventoryIds = append(result.InventoryIds, id.String())
	}
	for _, ingredient := range data.Ingredients {
		if !jsonnumber.SafeNonnegative(ingredient.Quantity) {
			return publicapi.MealItem{}, jsonnumber.ErrUnsafeInteger
		}
		result.Ingredients = append(result.Ingredients, publicapi.Ingredient{
			ProductId: ingredient.ProductID.String(),
			Quantity:  ingredient.Quantity,
		})
	}
	for _, line := range data.Allocations {
		if !jsonnumber.SafeNonnegative(line.Quantity) {
			return publicapi.MealItem{}, jsonnumber.ErrUnsafeInteger
		}
		result.Allocations = append(result.Allocations, publicapi.AllocationLine{
			InventoryId:   line.InventoryID.String(),
			ReservationId: line.ReservationID.String(),
			ProductId:     line.ProductID.String(),
			Quantity:      line.Quantity,
		})
	}
	if len(data.Shortages) > 0 {
		result.Shortages = &[]publicapi.Ingredient{}
		for _, shortage := range data.Shortages {
			if !jsonnumber.SafeNonnegative(shortage.Quantity) {
				return publicapi.MealItem{}, jsonnumber.ErrUnsafeInteger
			}
			*result.Shortages = append(
				*result.Shortages,
				publicapi.Ingredient{
					ProductId: shortage.ProductID.String(),
					Quantity:  shortage.Quantity,
				},
			)
		}
	}
	return result, nil
}

func parsePublicID(raw string) (uuid.UUID, bool) {
	id, err := uuid.Parse(raw)
	return id, err == nil && id != uuid.Nil()
}

func (h handler) ScheduleItem(
	ctx context.Context,
	req publicapi.ScheduleItemRequestObject,
) (publicapi.ScheduleItemResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	planID, ok := parsePublicID(req.PlanId)
	if !ok || req.Body == nil {
		return publicapi.ScheduleItem400Response{}, nil
	}
	input, ok := parseItemInput(planID, *req.Body)
	if !ok {
		return publicapi.ScheduleItem400Response{}, nil
	}
	item, err := h.svc.Schedule(ctx, owner, input)
	if errors.Is(err, domain.ErrPlanNotFound) {
		return publicapi.ScheduleItem404Response{}, nil
	}
	if errors.Is(err, domain.ErrResourceAccessDenied) {
		return publicapi.ScheduleItem403Response{}, nil
	}
	if errors.Is(err, domain.ErrInvalidItem) {
		return publicapi.ScheduleItem400Response{}, nil
	}
	if errors.Is(err, domain.ErrConcurrentUpdate) {
		return publicapi.ScheduleItem409Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	output, err := mealItemOutput(item)
	if err != nil {
		return nil, err
	}
	return publicapi.ScheduleItem201JSONResponse(output), nil
}

func parseItemInput(planID uuid.UUID, body publicapi.ItemInput) (app.ScheduleInput, bool) {
	var ok bool
	input := app.ScheduleInput{
		PlanID:      planID,
		ScheduledAt: body.ScheduledAt,
		Kind:        domain.ItemKind(body.Kind),
	}
	if (body.InventoryIds == nil) != (body.ShoppingListId == nil) {
		return app.ScheduleInput{}, false
	}
	if body.ShoppingListId != nil {
		input.ShoppingListID, ok = parsePublicID(*body.ShoppingListId)
		if !ok {
			return app.ScheduleInput{}, false
		}
	}
	if body.InventoryIds != nil {
		for _, raw := range *body.InventoryIds {
			id, ok := parsePublicID(raw)
			if !ok {
				return app.ScheduleInput{}, false
			}
			input.InventoryIDs = append(input.InventoryIDs, id)
		}
	}
	if body.RecipeId != nil {
		input.RecipeID, ok = parsePublicID(*body.RecipeId)
		if !ok {
			return app.ScheduleInput{}, false
		}
	}
	if body.ProductId != nil {
		input.ProductID, ok = parsePublicID(*body.ProductId)
		if !ok {
			return app.ScheduleInput{}, false
		}
	}
	if body.Servings != nil {
		if !domain.ValidServings(int64(*body.Servings)) {
			return app.ScheduleInput{}, false
		}
		input.Servings = int64(*body.Servings)
	}
	if body.Quantity != nil {
		if !domain.ValidQuantity(*body.Quantity) {
			return app.ScheduleInput{}, false
		}
		input.Quantity = *body.Quantity
	}
	return input, true
}

func (h handler) ReviseItem(
	ctx context.Context,
	req publicapi.ReviseItemRequestObject,
) (publicapi.ReviseItemResponseObject, error) {
	actor, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	planID, planOK := parsePublicID(req.PlanId)
	itemID, itemOK := parsePublicID(req.ItemId)
	revision, revisionOK := parsePublicID(req.Params.Revision)
	if !planOK || !itemOK || !revisionOK || req.Body == nil {
		return publicapi.ReviseItem400Response{}, nil
	}
	input, ok := parseItemInput(planID, *req.Body)
	if !ok {
		return publicapi.ReviseItem400Response{}, nil
	}
	err = h.svc.ReviseItem(ctx, actor, itemID, revision, input)
	switch {
	case errors.Is(err, domain.ErrPlanNotFound), errors.Is(err, domain.ErrItemNotFound):
		return publicapi.ReviseItem404Response{}, nil
	case errors.Is(err, domain.ErrResourceAccessDenied):
		return publicapi.ReviseItem403Response{}, nil
	case errors.Is(err, domain.ErrInvalidItem), errors.Is(err, domain.ErrInvalidTransition):
		return publicapi.ReviseItem400Response{}, nil
	case errors.Is(err, domain.ErrConcurrentUpdate):
		return publicapi.ReviseItem409Response{}, nil
	case err != nil:
		return nil, err
	default:
		return publicapi.ReviseItem202Response{}, nil
	}
}

func (h handler) GetItem(
	ctx context.Context,
	req publicapi.GetItemRequestObject,
) (publicapi.GetItemResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	planID, validPlan := parsePublicID(req.PlanId)
	itemID, validItem := parsePublicID(req.ItemId)
	if !validPlan || !validItem {
		return publicapi.GetItem400Response{}, nil
	}
	item, err := h.svc.GetItem(ctx, owner, planID, itemID)
	if errors.Is(err, domain.ErrPlanNotFound) || errors.Is(err, domain.ErrItemNotFound) {
		return publicapi.GetItem404Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	output, err := mealItemOutput(item)
	if err != nil {
		return nil, err
	}
	return publicapi.GetItem200JSONResponse(output), nil
}

func (h handler) GetItemByID(
	ctx context.Context,
	req publicapi.GetItemByIDRequestObject,
) (publicapi.GetItemByIDResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	itemID, valid := parsePublicID(req.ItemId)
	if !valid {
		return publicapi.GetItemByID400Response{}, nil
	}
	item, err := h.svc.GetItemByID(ctx, owner, itemID)
	if errors.Is(err, domain.ErrPlanNotFound) || errors.Is(err, domain.ErrItemNotFound) {
		return publicapi.GetItemByID404Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	output, err := mealItemOutput(item)
	if err != nil {
		return nil, err
	}
	return publicapi.GetItemByID200JSONResponse(output), nil
}

func (h handler) RescheduleItem(
	ctx context.Context,
	req publicapi.RescheduleItemRequestObject,
) (publicapi.RescheduleItemResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	planID, validPlan := parsePublicID(req.PlanId)
	itemID, validItem := parsePublicID(req.ItemId)
	if !validPlan || !validItem || req.Body == nil || req.Body.ScheduledAt.IsZero() {
		return publicapi.RescheduleItem400Response{}, nil
	}
	err = h.svc.RescheduleItem(ctx, owner, planID, itemID, req.Body.ScheduledAt)
	if errors.Is(err, domain.ErrPlanNotFound) || errors.Is(err, domain.ErrItemNotFound) {
		return publicapi.RescheduleItem404Response{}, nil
	}
	if errors.Is(err, domain.ErrInvalidItem) || errors.Is(err, domain.ErrInvalidTransition) {
		return publicapi.RescheduleItem400Response{}, nil
	}
	if errors.Is(err, domain.ErrResourceAccessDenied) {
		return publicapi.RescheduleItem403Response{}, nil
	}
	if errors.Is(err, domain.ErrConcurrentUpdate) {
		return publicapi.RescheduleItem409Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.RescheduleItem204Response{}, nil
}

func (h handler) ListCalendar(
	ctx context.Context,
	req publicapi.ListCalendarRequestObject,
) (publicapi.ListCalendarResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	planID, validPlan := parsePublicID(req.PlanId)
	if !validPlan || !req.Params.From.Before(req.Params.To) {
		return publicapi.ListCalendar400Response{}, nil
	}
	items, err := h.svc.ListCalendar(ctx, owner, planID, req.Params.From, req.Params.To)
	if errors.Is(err, domain.ErrPlanNotFound) {
		return publicapi.ListCalendar404Response{}, nil
	}
	if errors.Is(err, domain.ErrInvalidItem) {
		return publicapi.ListCalendar400Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]publicapi.MealItem, 0, len(items))
	for _, item := range items {
		output, err := mealItemOutput(item)
		if err != nil {
			return nil, err
		}
		result = append(result, output)
	}
	return publicapi.ListCalendar200JSONResponse{
		Items: result,
	}, nil
}

//nolint:dupl
func (h handler) CompleteItem(
	ctx context.Context,
	req publicapi.CompleteItemRequestObject,
) (publicapi.CompleteItemResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	planID, validPlan := parsePublicID(req.PlanId)
	itemID, validItem := parsePublicID(req.ItemId)
	if !validPlan || !validItem {
		return publicapi.CompleteItem400Response{}, nil
	}
	err = h.svc.CompleteItem(ctx, owner, planID, itemID)
	if errors.Is(err, domain.ErrPlanNotFound) {
		return publicapi.CompleteItem404Response{}, nil
	}
	if errors.Is(err, domain.ErrInvalidItem) || errors.Is(err, domain.ErrInvalidTransition) {
		return publicapi.CompleteItem400Response{}, nil
	}
	if errors.Is(err, domain.ErrConcurrentUpdate) {
		return publicapi.CompleteItem409Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.CompleteItem204Response{}, nil
}

//nolint:dupl
func (h handler) CancelItem(
	ctx context.Context,
	req publicapi.CancelItemRequestObject,
) (publicapi.CancelItemResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	planID, validPlan := parsePublicID(req.PlanId)
	itemID, validItem := parsePublicID(req.ItemId)
	if !validPlan || !validItem {
		return publicapi.CancelItem400Response{}, nil
	}
	err = h.svc.CancelItem(ctx, owner, planID, itemID)
	if errors.Is(err, domain.ErrPlanNotFound) {
		return publicapi.CancelItem404Response{}, nil
	}
	if errors.Is(err, domain.ErrInvalidItem) || errors.Is(err, domain.ErrInvalidTransition) {
		return publicapi.CancelItem400Response{}, nil
	}
	if errors.Is(err, domain.ErrConcurrentUpdate) {
		return publicapi.CancelItem409Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.CancelItem204Response{}, nil
}
