package events

import (
	"context"
	"fmt"

	"inventory/internal/inventory/domain"
	mealplannerevents "mealplanner/api/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
)

type planAccessApplier interface {
	ApplyPlanAccess(context.Context, domain.PlanAccessSnapshot) error
}

func (h *handler) applyPlanAccess(ctx context.Context, envelope event.Envelope) error {
	applier, ok := h.allocator.(planAccessApplier)
	if !ok {
		return fmt.Errorf("plan access applier is not configured")
	}
	var payload mealplannerevents.MealPlanAccessChanged
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	planID, err := eventID(payload.PlanId)
	if err != nil {
		return err
	}
	ownerID, err := eventID(payload.OwnerId)
	if err != nil {
		return err
	}
	snapshot := domain.PlanAccessSnapshot{
		PlanID:       planID,
		Version:      payload.Version,
		AuthorizerID: ownerID,
	}
	for _, raw := range payload.InventoryIds {
		id, err := eventID(raw)
		if err != nil {
			return err
		}
		snapshot.InventoryIDs = append(snapshot.InventoryIDs, id)
	}
	for _, member := range payload.Members {
		id, err := eventID(member.GetUserId())
		if err != nil {
			return err
		}
		role, err := domain.NewRole(member.GetRole())
		if err != nil {
			return err
		}
		snapshot.Members = append(snapshot.Members, domain.PlanAccessMember{
			UserID: id,
			Role:   role,
		})
	}
	return applier.ApplyPlanAccess(ctx, snapshot)
}
