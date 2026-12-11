package events

import (
	"context"
	"fmt"
	"log/slog"
	"uuid"

	inventoryevents "inventory/api/events"
	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"
	shoppingevents "shopping/api/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
)

const (
	inventoryProducer = "inventory"
	shoppingProducer  = "shopping"
)

type allocationHandler interface {
	ApplyAllocation(context.Context, app.AllocationResult) error
	ConfirmCancellation(context.Context, app.CancellationConfirmation) error
	ConfirmCompletion(context.Context, app.CompletionConfirmation) error
	RetryAfterPurchase(context.Context, app.PurchaseConfirmation) error
	BindWeeklyShortages(context.Context, app.WeeklyShortageConfirmation) error
	RejectWeeklyShortages(context.Context, app.WeeklyShortageConfirmation) error
}
type handler struct {
	service allocationHandler
}

func NewHandler(_ *slog.Logger, service allocationHandler) event.Handler {
	return &handler{
		service: service,
	}
}
func parseID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil() {
		return uuid.Nil(), fmt.Errorf("invalid event identifier %q", raw)
	}
	return id, nil
}
func (h *handler) Handle(ctx context.Context, envelope event.Envelope) error {
	switch {
	case envelope.Producer() == inventoryProducer && envelope.Type() == "AllocationCancelled":
		return h.confirmInventoryCancellation(ctx, envelope)
	case envelope.Producer() == shoppingProducer && envelope.Type() == "WeeklyShortagesRecorded":
		return h.weeklyRecorded(ctx, envelope)
	case envelope.Producer() == shoppingProducer && envelope.Type() == "WeeklyShortagesRejected":
		return h.weeklyRejected(ctx, envelope)
	case envelope.Producer() == shoppingProducer && envelope.Type() == "ShortagesCancelled":
		return h.confirmShoppingCancellation(ctx, envelope)
	case envelope.Producer() == inventoryProducer && envelope.Type() == "AllocationConsumed":
		return h.confirmConsumption(ctx, envelope)
	case envelope.Producer() == inventoryProducer && envelope.Type() == "AllocationCompleted":
		return h.applyAllocation(ctx, envelope)
	case envelope.Producer() == inventoryProducer && envelope.Type() == "StockReplenished":
		return h.retryAfterPurchase(ctx, envelope)
	case envelope.Producer() == shoppingProducer && envelope.Type() == "PurchaseConfirmed":
		return nil
	default:
		return fmt.Errorf("unsupported event %s.%s", envelope.Producer(), envelope.Type())
	}
}

func (h *handler) retryAfterPurchase(ctx context.Context, envelope event.Envelope) error {
	var payload inventoryevents.StockReplenished
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	if payload.MealPlanId == "" &&
		payload.MealItemId == "" &&
		payload.Revision == "" {
		return nil
	}
	actor, err := parseID(payload.ActorId)
	if err != nil {
		return err
	}
	plan, err := parseID(payload.MealPlanId)
	if err != nil {
		return err
	}
	item, err := parseID(payload.MealItemId)
	if err != nil {
		return err
	}
	revision, err := parseID(payload.Revision)
	if err != nil {
		return err
	}
	list, err := parseID(payload.ShoppingListId)
	if err != nil {
		return err
	}
	var operation uuid.UUID

	if payload.DemandId != "" {
		if _, err := parseID(payload.DemandId); err != nil {
			return err
		}
		operation, err = parseID(payload.OperationId)
		if err != nil {
			return err
		}
	}
	return h.service.RetryAfterPurchase(
		ctx,
		app.PurchaseConfirmation{
			ActorID:        actor,
			PlanID:         plan,
			ItemID:         item,
			Revision:       revision,
			ShoppingListID: list,
			OperationID:    operation,
		},
	)
}

func (h *handler) confirmInventoryCancellation(ctx context.Context, envelope event.Envelope) error {
	var payload inventoryevents.AllocationCancelled
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	return h.confirm(
		ctx,
		payload.ActorId,
		payload.PlanId,
		payload.ItemId,
		payload.Revision,
		payload.ShoppingListId,
		payload.WeekStart,
		domain.InventoryParticipant,
	)
}

func (h *handler) confirmShoppingCancellation(ctx context.Context, envelope event.Envelope) error {
	var payload shoppingevents.ShortagesCancelled
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	return h.confirm(
		ctx,
		payload.ActorId,
		payload.PlanId,
		payload.ItemId,
		payload.Revision,
		payload.ShoppingListId,
		payload.WeekStart,
		domain.ShoppingParticipant,
	)
}

func (h *handler) confirmConsumption(ctx context.Context, envelope event.Envelope) error {
	var payload inventoryevents.AllocationConsumed
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	return h.complete(
		ctx,
		payload.ActorId,
		payload.PlanId,
		payload.ItemId,
		payload.Revision,
		payload.ShoppingListId,
		payload.WeekStart,
	)
}

func (h *handler) applyAllocation(ctx context.Context, envelope event.Envelope) error {
	var payload inventoryevents.AllocationCompleted
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	plan, err := parseID(payload.PlanId)
	if err != nil {
		return err
	}
	item, err := parseID(payload.ItemId)
	if err != nil {
		return err
	}
	revision, err := parseID(payload.Revision)
	if err != nil {
		return err
	}
	actor, err := parseID(payload.ActorId)
	if err != nil {
		return err
	}
	shopping, err := parseShoppingRoute(payload.ShoppingListId, payload.WeekStart)
	if err != nil {
		return err
	}
	result := app.AllocationResult{
		PlanID:         plan,
		ItemID:         item,
		Revision:       revision,
		ActorID:        actor,
		ShoppingListID: shopping,
		WeekStart:      payload.WeekStart,
		Version:        payload.ResultVersion,
	}
	for _, line := range payload.Allocations {
		inventory, err := parseID(line.GetInventoryId())
		if err != nil {
			return err
		}
		reservation, err := parseID(line.GetReservationId())
		if err != nil {
			return err
		}
		product, err := parseID(line.GetProductId())
		if err != nil {
			return err
		}
		result.Allocations = append(
			result.Allocations,
			domain.AllocationLine{
				InventoryID:   inventory,
				ReservationID: reservation,
				ProductID:     product,
				Quantity:      line.GetQuantity(),
			},
		)
	}
	for _, line := range payload.Shortages {
		product, err := parseID(line.GetProductId())
		if err != nil {
			return err
		}
		result.Shortages = append(result.Shortages, domain.Ingredient{
			ProductID: product,
			Quantity:  line.GetQuantity(),
		})
	}
	return h.service.ApplyAllocation(ctx, result)
}

func (h *handler) complete(ctx context.Context, actorRaw, planRaw, itemRaw, revisionRaw, listRaw, week string) error {
	actor, err := parseID(actorRaw)
	if err != nil {
		return err
	}
	plan, err := parseID(planRaw)
	if err != nil {
		return err
	}
	item, err := parseID(itemRaw)
	if err != nil {
		return err
	}
	revision, err := parseID(revisionRaw)
	if err != nil {
		return err
	}
	list, err := parseShoppingRoute(listRaw, week)
	if err != nil {
		return err
	}
	return h.service.ConfirmCompletion(
		ctx,
		app.CompletionConfirmation{
			ActorID:        actor,
			PlanID:         plan,
			ItemID:         item,
			Revision:       revision,
			ShoppingListID: list,
			WeekStart:      week,
		},
	)
}

func (h *handler) confirm(
	ctx context.Context,
	actorRaw, planRaw, itemRaw, revisionRaw, listRaw, week string,
	participant domain.CancellationParticipant,
) error {
	actor, err := parseID(actorRaw)
	if err != nil {
		return err
	}
	plan, err := parseID(planRaw)
	if err != nil {
		return err
	}
	item, err := parseID(itemRaw)
	if err != nil {
		return err
	}
	revision, err := parseID(revisionRaw)
	if err != nil {
		return err
	}
	list, err := parseShoppingRoute(listRaw, week)
	if err != nil {
		return err
	}
	return h.service.ConfirmCancellation(
		ctx,
		app.CancellationConfirmation{
			ActorID:        actor,
			PlanID:         plan,
			ItemID:         item,
			Revision:       revision,
			ShoppingListID: list,
			WeekStart:      week,
			Participant:    participant,
		},
	)
}

func parseShoppingRoute(raw, week string) (uuid.UUID, error) {
	if week == "" {
		return parseID(raw)
	}
	if raw != "" || !domain.ValidWeekStart(week) {
		return uuid.Nil(), fmt.Errorf("invalid weekly shopping route")
	}
	return uuid.Nil(), nil
}

func (h *handler) weeklyRecorded(ctx context.Context, envelope event.Envelope) error {
	var payload shoppingevents.WeeklyShortagesRecorded
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	input, err := parseWeeklyConfirmation(
		payload.ActorId,
		payload.PlanId,
		payload.ItemId,
		payload.Revision,
		payload.WeekStart,
	)
	if err != nil {
		return err
	}
	input.ListID, err = parseID(payload.ShoppingListId)
	if err != nil {
		return err
	}
	return h.service.BindWeeklyShortages(ctx, input)
}

func (h *handler) weeklyRejected(ctx context.Context, envelope event.Envelope) error {
	var payload shoppingevents.WeeklyShortagesRejected
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	input, err := parseWeeklyConfirmation(
		payload.ActorId,
		payload.PlanId,
		payload.ItemId,
		payload.Revision,
		payload.WeekStart,
	)
	if err != nil {
		return err
	}
	return h.service.RejectWeeklyShortages(ctx, input)
}

func parseWeeklyConfirmation(actor, plan, item, revision, week string) (app.WeeklyShortageConfirmation, error) {
	var input app.WeeklyShortageConfirmation
	if !domain.ValidWeekStart(week) {
		return input, fmt.Errorf("invalid weekly shopping confirmation")
	}
	input.WeekStart = week
	for _, field := range []struct {
		raw string
		id  *uuid.UUID
	}{
		{
			raw: actor,
			id:  &input.ActorID,
		},
		{
			raw: plan,
			id:  &input.PlanID,
		},
		{
			raw: item,
			id:  &input.ItemID,
		},
		{
			raw: revision,
			id:  &input.Revision,
		},
	} {
		id, err := parseID(field.raw)
		if err != nil {
			return input, err
		}
		*field.id = id
	}
	return input, nil
}
