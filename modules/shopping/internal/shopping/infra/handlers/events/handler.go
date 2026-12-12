package events

import (
	"context"
	"fmt"
	"log/slog"
	"uuid"

	inventoryevents "inventory/api/events"
	mealplannerevents "mealplanner/api/events"
	"shopping/internal/shopping/app"
	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/planaccess"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
)

const inventoryProducer = "inventory"

type shortageRecorder interface {
	ApplyPlanAccess(context.Context, domain.PlanAccessSnapshot) error
	RecordShortages(context.Context, app.AllocationResult) error
	CancelShortages(context.Context, uuid.UUID, uuid.UUID, domain.Source) error
	CancelWeeklyShortages(context.Context, uuid.UUID, string, domain.Source) error
	ConfirmReplenishment(context.Context, domain.Replenishment) error
	ResolvePurchaseAllocation(context.Context, domain.PurchaseResolution) error
}
type handler struct {
	service shortageRecorder
}

func NewHandler(_ *slog.Logger, service shortageRecorder) event.Handler {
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

func parseListRoute(listID, weekStart string) (uuid.UUID, error) {
	if weekStart == "" {
		return parseID(listID)
	}
	if listID != "" {
		return uuid.Nil(), domain.ErrInvalidDemand
	}
	return uuid.Nil(), nil
}
func (h *handler) Handle(ctx context.Context, envelope event.Envelope) error {
	if envelope.Producer() == "mealplanner" && envelope.Type() == "MealPlanAccessChanged" {
		return h.applyPlanAccess(ctx, envelope)
	}
	if envelope.Producer() == "mealplanner" && envelope.Type() == "MealCancellationRequested" {
		return h.cancel(ctx, envelope)
	}
	if envelope.Producer() == inventoryProducer && envelope.Type() == "StockAdjusted" {
		return nil
	}
	if envelope.Producer() == inventoryProducer && envelope.Type() == "StockReplenished" {
		return h.confirmReplenishment(ctx, envelope)
	}
	if envelope.Producer() == inventoryProducer && envelope.Type() == "PurchaseAllocationResolved" {
		return h.resolvePurchase(ctx, envelope)
	}
	if envelope.Producer() != inventoryProducer || envelope.Type() != "AllocationCompleted" {
		return fmt.Errorf("unsupported event %s.%s", envelope.Producer(), envelope.Type())
	}
	var payload inventoryevents.AllocationCompleted
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	actor, err := parseID(payload.ActorId)
	if err != nil {
		return err
	}
	list, err := parseListRoute(payload.ShoppingListId, payload.WeekStart)
	if err != nil {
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
	result := app.AllocationResult{
		ActorID: actor,
		ListID:  list,
		Source: domain.Source{
			MealPlanID: plan,
			MealItemID: item,
			Revision:   revision,
		},
		Version:   payload.ResultVersion,
		WeekStart: payload.WeekStart,
	}
	for _, shortage := range payload.Shortages {
		product, err := parseID(shortage.GetProductId())
		if err != nil {
			return err
		}
		result.Shortages = append(result.Shortages, app.Shortage{
			ProductID: product,
			Quantity:  shortage.GetQuantity(),
		})
	}
	return h.service.RecordShortages(ctx, result)
}

func (h *handler) cancel(ctx context.Context, envelope event.Envelope) error {
	var payload mealplannerevents.MealCancellationRequested
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	actor, err := parseID(payload.ActorId)
	if err != nil {
		return err
	}
	list, err := parseListRoute(payload.ShoppingListId, payload.WeekStart)
	if err != nil {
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
	source := domain.Source{
		MealPlanID: plan,
		MealItemID: item,
		Revision:   revision,
	}
	if payload.WeekStart != "" {
		return h.service.CancelWeeklyShortages(ctx, actor, payload.WeekStart, source)
	}
	return h.service.CancelShortages(ctx, actor, list, source)
}

func (h *handler) applyPlanAccess(ctx context.Context, envelope event.Envelope) error {
	var payload mealplannerevents.MealPlanAccessChanged
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	snapshot, err := planaccess.Decode(&payload)
	if err != nil {
		return err
	}
	return h.service.ApplyPlanAccess(ctx, snapshot)
}
