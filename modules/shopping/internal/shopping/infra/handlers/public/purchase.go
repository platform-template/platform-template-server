package public

import (
	"context"
	"errors"

	publicapi "shopping/api/server/publicapi"
	"shopping/internal/shopping/domain"
)

func (h handler) ListPurchases(
	ctx context.Context,
	req publicapi.ListPurchasesRequestObject,
) (publicapi.ListPurchasesResponseObject, error) {
	actor, err := authenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	listID, demandID, err := parseDemandIDs(req.Id, req.DemandId)
	if err != nil {
		return publicapi.ListPurchases400Response{}, nil
	}
	purchases, err := h.svc.ListPurchases(ctx, actor, listID, demandID)
	if errors.Is(err, domain.ErrListNotFound) || errors.Is(err, domain.ErrInvalidDemand) {
		return publicapi.ListPurchases404Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]publicapi.Purchase, 0, len(purchases))
	for _, purchase := range purchases {
		status := publicapi.Pending
		if purchase.Replenished {
			status = publicapi.Replenished
		}
		result = append(result, publicapi.Purchase{
			OperationId: purchase.ID.String(),
			InventoryId: purchase.InventoryID.String(),
			ProductId:   purchase.ProductID.String(),
			Quantity:    purchase.Quantity,
			Status:      status,
		})
	}
	return publicapi.ListPurchases200JSONResponse{Purchases: result}, nil
}
