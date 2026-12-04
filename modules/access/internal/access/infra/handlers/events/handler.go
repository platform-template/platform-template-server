package events

import (
	"context"
	"fmt"
	"uuid"

	"access/internal/access/domain"

	accessevents "access/api/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
)

type ownerRegistrar interface {
	RegisterOwner(context.Context, domain.Resource, uuid.UUID) error
}

type handler struct {
	registrar ownerRegistrar
}

func NewHandler(registrar ownerRegistrar) event.Handler {
	return &handler{
		registrar: registrar,
	}
}

func (h *handler) Handle(ctx context.Context, envelope event.Envelope) error {
	if envelope.Type() == "ResourceOwnerRegistrationRequested" {
		return h.registerOwner(ctx, envelope)
	}
	return fmt.Errorf("unsupported event type %q", envelope.Type())
}

func (h *handler) registerOwner(ctx context.Context, envelope event.Envelope) error {
	var payload accessevents.ResourceOwnerRegistrationRequested
	if err := envelope.UnmarshalPayload(&payload); err != nil {
		return err
	}
	var expected domain.ResourceType
	switch envelope.Producer() {
	case "inventory":
		expected = domain.InventoryResource
	case "recipes":
		expected = domain.RecipeResource
	case "mealplanner":
		expected = domain.MealPlanResource
	case "shopping":
		expected = domain.ShoppingListResource
	default:
		return domain.ErrInvalidResourceType
	}
	if payload.GetResourceType() != string(expected) {
		return domain.ErrInvalidResourceType
	}
	id, err := uuid.Parse(payload.GetResourceId())
	if err != nil {
		return domain.ErrInvalidResourceID
	}
	resource, err := domain.NewResource(expected, id)
	if err != nil {
		return err
	}
	owner, err := uuid.Parse(payload.GetOwnerId())
	if err != nil || owner == uuid.Nil() {
		return domain.ErrInvalidGrant
	}
	return h.registrar.RegisterOwner(ctx, resource, owner)
}
