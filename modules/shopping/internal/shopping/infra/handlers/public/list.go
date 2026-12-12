package public

import (
	"context"
	"errors"
	"uuid"

	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"

	publicapi "shopping/api/server/publicapi"
	"shopping/internal/shopping/domain"
)

func authenticatedUser(ctx context.Context) (uuid.UUID, error) {
	user, ok := ctx.Value(userIDKey{}).(uuid.UUID)
	if !ok || user == uuid.Nil() {
		return uuid.Nil(), errors.New("missing authenticated user")
	}
	return user, nil
}
func listOutput(list *domain.List) publicapi.ShoppingList {
	output := publicapi.ShoppingList{
		Id:   list.ID().String(),
		Name: list.Name(),
	}
	if planID := list.WeeklyPlanID(); planID != uuid.Nil() {
		value := planID.String()
		output.WeeklyPlanId = &value
	}
	return output
}

func demandOutput(demand *domain.Demand) (publicapi.ShoppingDemand, error) {
	data := demand.Data()
	remaining := demand.Remaining()
	if !jsonnumber.SafeNonnegative(data.Required, data.Purchased, data.Pending, remaining) {
		return publicapi.ShoppingDemand{}, jsonnumber.ErrUnsafeInteger
	}
	var remainingQuantity *int64
	if data.Source == nil || data.Cancelled || data.AllocationShortage != nil {
		remainingQuantity = &remaining
	}
	return publicapi.ShoppingDemand{
		Id:        data.ID.String(),
		ProductId: data.ProductID.String(),
		Required:  data.Required,
		Purchased: data.Purchased,
		Remaining: remainingQuantity,
		Pending:   data.Pending,
		Cancelled: data.Cancelled,
		Automatic: data.Source != nil,
	}, nil
}

func (h handler) ListLists(
	ctx context.Context,
	_ publicapi.ListListsRequestObject,
) (publicapi.ListListsResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	lists, roles, err := h.svc.ListListsWithRoles(ctx, owner)
	if err != nil {
		return nil, err
	}
	result := make([]publicapi.ShoppingList, 0, len(lists))
	for _, list := range lists {
		output := listOutput(list)
		role := roles[list.ID()]
		output.Role = &role
		completed := list.Completed()
		output.Completed = &completed
		result = append(result, output)
	}
	return publicapi.ListLists200JSONResponse{
		Lists: result,
	}, nil
}

func (h handler) CreateList(
	ctx context.Context,
	req publicapi.CreateListRequestObject,
) (publicapi.CreateListResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return publicapi.CreateList400Response{}, nil
	}
	list, err := h.svc.CreateList(ctx, owner, req.Body.Name)
	if errors.Is(err, domain.ErrInvalidList) {
		return publicapi.CreateList400Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.CreateList201JSONResponse(listOutput(list)), nil
}

func (h handler) GetList(
	ctx context.Context,
	req publicapi.GetListRequestObject,
) (publicapi.GetListResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil || id == uuid.Nil() {
		return publicapi.GetList400Response{}, nil
	}
	list, err := h.svc.GetList(ctx, owner, id)
	if errors.Is(err, domain.ErrListNotFound) {
		return publicapi.GetList404Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.GetList200JSONResponse(listOutput(list)), nil
}

func (h handler) RenameList(
	ctx context.Context,
	req publicapi.RenameListRequestObject,
) (publicapi.RenameListResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil || id == uuid.Nil() || req.Body == nil {
		return publicapi.RenameList400Response{}, nil
	}
	err = h.svc.RenameList(ctx, owner, id, req.Body.Name)
	if errors.Is(err, domain.ErrListNotFound) {
		return publicapi.RenameList404Response{}, nil
	}
	if errors.Is(err, domain.ErrInvalidList) {
		return publicapi.RenameList400Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.RenameList204Response{}, nil
}

func (h handler) CreateManualDemand(
	ctx context.Context,
	req publicapi.CreateManualDemandRequestObject,
) (publicapi.CreateManualDemandResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	listID, err := uuid.Parse(req.Id)
	if err != nil || listID == uuid.Nil() || req.Body == nil {
		return publicapi.CreateManualDemand400Response{}, nil
	}
	productID, err := uuid.Parse(req.Body.ProductId)
	if err != nil || productID == uuid.Nil() || !domain.ValidQuantity(req.Body.Quantity) {
		return publicapi.CreateManualDemand400Response{}, nil
	}
	operationID := uuid.New()
	if req.Body.OperationId != nil {
		operationID, err = uuid.Parse(*req.Body.OperationId)
		if err != nil || operationID == uuid.Nil() {
			return publicapi.CreateManualDemand400Response{}, nil
		}
	}
	demand, err := h.svc.AddManualDemand(ctx, owner, listID, productID, operationID, req.Body.Quantity)
	if errors.Is(err, domain.ErrListNotFound) {
		return publicapi.CreateManualDemand404Response{}, nil
	}
	if errors.Is(err, domain.ErrInvalidDemand) || errors.Is(err, domain.ErrDemandConflict) {
		return publicapi.CreateManualDemand400Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	output, err := demandOutput(demand)
	if err != nil {
		return nil, err
	}
	return publicapi.CreateManualDemand201JSONResponse(output), nil
}

func (h handler) ListDemands(
	ctx context.Context,
	req publicapi.ListDemandsRequestObject,
) (publicapi.ListDemandsResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	listID, err := uuid.Parse(req.Id)
	if err != nil || listID == uuid.Nil() {
		return publicapi.ListDemands400Response{}, nil
	}
	demands, err := h.svc.ListDemands(ctx, owner, listID)
	if errors.Is(err, domain.ErrListNotFound) {
		return publicapi.ListDemands404Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]publicapi.ShoppingDemand, 0, len(demands))
	waiting := make(map[uuid.UUID]struct{})
	for _, demand := range demands {
		output, err := demandOutput(demand)
		if err != nil {
			return nil, err
		}
		result = append(result, output)
		data := demand.Data()
		if data.Source != nil && !data.Cancelled &&
			(data.Pending > 0 || data.AllocationShortage == nil || demand.Remaining() > 0) {
			waiting[data.Source.MealItemID] = struct{}{}
		}
	}
	count := len(waiting)
	return publicapi.ListDemands200JSONResponse{
		Demands:          result,
		WaitingMealItems: &count,
	}, nil
}

func (h handler) UpdateManualDemand(
	ctx context.Context,
	req publicapi.UpdateManualDemandRequestObject,
) (publicapi.UpdateManualDemandResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	listID, demandID, err := parseDemandIDs(req.Id, req.DemandId)
	if err != nil || req.Body == nil || !domain.ValidQuantity(req.Body.Quantity) {
		return publicapi.UpdateManualDemand400Response{}, nil
	}
	err = h.svc.UpdateManualDemand(ctx, owner, listID, demandID, req.Body.Quantity)
	if errors.Is(err, domain.ErrListNotFound) || errors.Is(err, domain.ErrInvalidDemand) {
		return publicapi.UpdateManualDemand404Response{}, nil
	}
	if errors.Is(err, domain.ErrAutomaticDemand) {
		return publicapi.UpdateManualDemand400Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.UpdateManualDemand204Response{}, nil
}

func (h handler) DeleteManualDemand(
	ctx context.Context,
	req publicapi.DeleteManualDemandRequestObject,
) (publicapi.DeleteManualDemandResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	listID, demandID, err := parseDemandIDs(req.Id, req.DemandId)
	if err != nil {
		return publicapi.DeleteManualDemand400Response{}, nil
	}
	err = h.svc.DeleteManualDemand(ctx, owner, listID, demandID)
	if errors.Is(err, domain.ErrListNotFound) || errors.Is(err, domain.ErrInvalidDemand) {
		return publicapi.DeleteManualDemand404Response{}, nil
	}
	if errors.Is(err, domain.ErrAutomaticDemand) {
		return publicapi.DeleteManualDemand400Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.DeleteManualDemand204Response{}, nil
}

func (h handler) ConfirmPurchase(
	ctx context.Context,
	req publicapi.ConfirmPurchaseRequestObject,
) (publicapi.ConfirmPurchaseResponseObject, error) {
	owner, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	listID, err := uuid.Parse(req.Id)
	if err != nil || listID == uuid.Nil() || req.Body == nil {
		return publicapi.ConfirmPurchase400Response{}, nil
	}
	demandID, err := uuid.Parse(req.DemandId)
	if err != nil || demandID == uuid.Nil() {
		return publicapi.ConfirmPurchase400Response{}, nil
	}
	operationID, err := uuid.Parse(req.Body.OperationId)
	if err != nil || operationID == uuid.Nil() {
		return publicapi.ConfirmPurchase400Response{}, nil
	}
	inventoryID, err := uuid.Parse(req.Body.InventoryId)
	if err != nil || inventoryID == uuid.Nil() || req.Body.Quantity <= 0 ||
		!jsonnumber.SafeNonnegative(req.Body.Quantity) {
		return publicapi.ConfirmPurchase400Response{}, nil
	}
	err = h.svc.ConfirmPurchase(ctx, owner, listID, operationID, demandID, inventoryID, req.Body.Quantity)
	if errors.Is(err, domain.ErrInventoryAccess) {
		return publicapi.ConfirmPurchase403Response{}, nil
	}
	if errors.Is(err, domain.ErrListNotFound) || errors.Is(err, domain.ErrInvalidDemand) {
		return publicapi.ConfirmPurchase404Response{}, nil
	}
	if errors.Is(err, domain.ErrInvalidPurchase) || errors.Is(err, domain.ErrDemandConflict) {
		return publicapi.ConfirmPurchase400Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return publicapi.ConfirmPurchase202Response{}, nil
}

func parseDemandIDs(rawListID, rawDemandID string) (listID, demandID uuid.UUID, _ error) {
	listID, err := uuid.Parse(rawListID)
	if err != nil || listID == uuid.Nil() {
		return uuid.Nil(), uuid.Nil(), domain.ErrInvalidDemand
	}
	demandID, err = uuid.Parse(rawDemandID)
	if err != nil || demandID == uuid.Nil() {
		return uuid.Nil(), uuid.Nil(), domain.ErrInvalidDemand
	}
	return listID, demandID, nil
}
