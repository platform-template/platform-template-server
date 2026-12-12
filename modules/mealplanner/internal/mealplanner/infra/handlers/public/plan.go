package public

import (
	"context"
	"errors"
	"uuid"

	publicapi "mealplanner/api/server/publicapi"
	"mealplanner/internal/mealplanner/domain"
)

func authenticatedUser(ctx context.Context) (uuid.UUID, error) {
	user, ok := ctx.Value(userIDKey{}).(uuid.UUID)
	if !ok || user == uuid.Nil() {
		return uuid.Nil(), errors.New("missing authenticated user")
	}
	return user, nil
}
func planOutput(plan *domain.Plan) publicapi.Plan {
	inventories := plan.InventoryIDs()
	ids := make([]string, 0, len(inventories))
	for _, id := range inventories {
		ids = append(ids, id.String())
	}
	return publicapi.Plan{
		Id:           plan.ID().String(),
		Name:         plan.Name(),
		InventoryIds: ids,
		TimeZone:     plan.TimeZone(),
	}
}

func parsePlanInventoryIDs(raw []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(raw))
	for _, value := range raw {
		id, err := uuid.Parse(value)
		if err != nil || id == uuid.Nil() {
			return nil, domain.ErrInvalidPlan
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (h handler) ListPlans(
	ctx context.Context,
	_ publicapi.ListPlansRequestObject,
) (publicapi.ListPlansResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	plans, roles, err := h.svc.ListPlansWithRoles(ctx, owner)
	if err != nil {
		return nil, err
	}
	result := make([]publicapi.Plan, 0, len(plans))
	for _, plan := range plans {
		output := planOutput(plan)
		role := roles[plan.ID()]
		output.Role = &role
		result = append(result, output)
	}
	return publicapi.ListPlans200JSONResponse{
		Plans: result,
	}, nil
}

func (h handler) CreatePlan(
	ctx context.Context,
	req publicapi.CreatePlanRequestObject,
) (publicapi.CreatePlanResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return publicapi.CreatePlan400Response{}, nil
	}
	var inventoryIDs []uuid.UUID
	if req.Body.InventoryIds != nil {
		inventoryIDs, err = parsePlanInventoryIDs(*req.Body.InventoryIds)
		if err != nil {
			return publicapi.CreatePlan400Response{}, nil
		}
	}
	timeZone := "UTC"
	if req.Body.TimeZone != nil {
		timeZone = *req.Body.TimeZone
	}
	plan, err := h.svc.CreatePlanWithSettings(ctx, owner, req.Body.Name, inventoryIDs, timeZone)
	if errors.Is(err, domain.ErrInvalidPlan) {
		return publicapi.CreatePlan400Response{}, nil
	}
	if errors.Is(err, domain.ErrResourceAccessDenied) {
		return publicapi.CreatePlan403Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.CreatePlan201JSONResponse(planOutput(plan)), nil
}

func (h handler) GetPlan(
	ctx context.Context,
	req publicapi.GetPlanRequestObject,
) (publicapi.GetPlanResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil || id == uuid.Nil() {
		return publicapi.GetPlan400Response{}, nil
	}
	plan, err := h.svc.GetPlan(ctx, owner, id)
	if errors.Is(err, domain.ErrPlanNotFound) {
		return publicapi.GetPlan404Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.GetPlan200JSONResponse(planOutput(plan)), nil
}

func (h handler) RenamePlan(
	ctx context.Context,
	req publicapi.RenamePlanRequestObject,
) (publicapi.RenamePlanResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil || id == uuid.Nil() || req.Body == nil {
		return publicapi.RenamePlan400Response{}, nil
	}
	err = h.svc.RenamePlan(ctx, owner, id, req.Body.Name)
	if errors.Is(err, domain.ErrPlanNotFound) {
		return publicapi.RenamePlan404Response{}, nil
	}
	if errors.Is(err, domain.ErrInvalidPlan) {
		return publicapi.RenamePlan400Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.RenamePlan204Response{}, nil
}

func (h handler) UpdatePlanInventories(
	ctx context.Context,
	req publicapi.UpdatePlanInventoriesRequestObject,
) (publicapi.UpdatePlanInventoriesResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil || id == uuid.Nil() || req.Body == nil {
		return publicapi.UpdatePlanInventories400Response{}, nil
	}
	ids, err := parsePlanInventoryIDs(req.Body.InventoryIds)
	if err != nil {
		return publicapi.UpdatePlanInventories400Response{}, nil
	}
	err = h.svc.UpdatePlanInventories(ctx, owner, id, ids)
	switch {
	case errors.Is(err, domain.ErrInvalidPlan):
		return publicapi.UpdatePlanInventories400Response{}, nil
	case errors.Is(err, domain.ErrResourceAccessDenied):
		return publicapi.UpdatePlanInventories403Response{}, nil
	case errors.Is(err, domain.ErrPlanNotFound):
		return publicapi.UpdatePlanInventories404Response{}, nil
	case err != nil:
		return nil, err
	default:
		return publicapi.UpdatePlanInventories204Response{}, nil
	}
}

func (h handler) GetSharingPreview(
	ctx context.Context,
	req publicapi.GetSharingPreviewRequestObject,
) (publicapi.GetSharingPreviewResponseObject, error) {
	actor, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil || id == uuid.Nil() {
		return publicapi.GetSharingPreview400Response{}, nil
	}
	inventories, lists, err := h.svc.GetSharingPreview(ctx, actor, id)
	if errors.Is(err, domain.ErrPlanNotFound) {
		return publicapi.GetSharingPreview404Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	output := publicapi.SharingPreview{
		InventoryIds: make([]string, 0, len(inventories)),
		WeeklyLists:  make([]publicapi.LinkedWeeklyList, 0, len(lists)),
	}
	for _, inventory := range inventories {
		output.InventoryIds = append(output.InventoryIds, inventory.String())
	}
	for _, list := range lists {
		output.WeeklyLists = append(output.WeeklyLists, publicapi.LinkedWeeklyList{
			Id:   list.ID.String(),
			Name: list.Name,
		})
	}
	return publicapi.GetSharingPreview200JSONResponse(output), nil
}
