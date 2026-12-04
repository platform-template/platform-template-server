package public

import (
	"context"
	"errors"
	"uuid"

	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"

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
		if !jsonnumber.SafeNonnegative(purchase.Quantity) {
			return nil, jsonnumber.ErrUnsafeInteger
		}
		status := publicapi.Pending
		if purchase.Replenished {
			status = publicapi.Replenished
		}
		output := publicapi.Purchase{
			OperationId:      purchase.ID.String(),
			InventoryId:      purchase.InventoryID.String(),
			ProductId:        purchase.ProductID.String(),
			Quantity:         purchase.Quantity,
			Status:           status,
			AllocationStatus: publicapi.Unknown,
		}
		if purchase.AllocationExpected != nil {
			output.AllocationStatus = publicapi.NotApplicable
			if *purchase.AllocationExpected {
				output.AllocationStatus = publicapi.AwaitingAllocation
			}
		}
		if allocation := purchase.Allocation; allocation != nil {
			if !jsonnumber.SafeNonnegative(allocation.ReservedQuantity) ||
				!jsonnumber.SafeUnsigned(allocation.ResultVersion) {
				return nil, jsonnumber.ErrUnsafeInteger
			}
			output.AllocationStatus = publicapi.Resolved
			output.ReservedQuantity = &allocation.ReservedQuantity
			output.AllocationVersion = &allocation.ResultVersion
			if allocation.ReservationID != uuid.Nil() {
				id := allocation.ReservationID.String()
				output.ReservationId = &id
			}
		}
		result = append(result, output)
	}
	return publicapi.ListPurchases200JSONResponse{Purchases: result}, nil
}
