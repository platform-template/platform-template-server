package public

import (
	"context"
	"errors"
	"uuid"

	api "subscription/api/server/publicapi"
	"subscription/internal/subscription/domain"
)

func keyFromID(user uuid.UUID, raw string) (domain.Key, error) {
	id, err := uuid.Parse(raw)
	key := domain.Key{UserID: user, ID: id}
	if err != nil || !key.Valid() {
		return domain.Key{}, domain.ErrInvalidSubscription
	}
	return key, nil
}

func (h handler) StartSubscription(
	ctx context.Context,
	req api.StartSubscriptionRequestObject,
) (api.StartSubscriptionResponseObject, error) {
	actor, ok := ctx.Value(actorKey{}).(uuid.UUID)
	if !ok || actor == uuid.Nil() {
		return api.StartSubscription401Response{}, nil
	}
	if req.Body == nil {
		return api.StartSubscription400Response{}, nil
	}
	key, err := keyFromID(actor, req.Body.Id)
	if err != nil {
		return api.StartSubscription400Response{}, nil
	}
	if err := h.subscriptions.Start(ctx, key); err != nil {
		return api.StartSubscription503Response{}, nil
	}
	return api.StartSubscription202Response{}, nil
}

func (h handler) GetSubscription(
	ctx context.Context,
	req api.GetSubscriptionRequestObject,
) (api.GetSubscriptionResponseObject, error) {
	actor, ok := ctx.Value(actorKey{}).(uuid.UUID)
	if !ok || actor == uuid.Nil() {
		return api.GetSubscription401Response{}, nil
	}
	key, err := keyFromID(actor, req.Id)
	if err != nil {
		return api.GetSubscription400Response{}, nil
	}
	record, err := h.subscriptions.Get(ctx, key)
	if errors.Is(err, domain.ErrSubscriptionNotFound) {
		return api.GetSubscription404Response{}, nil
	}
	if err != nil {
		return api.GetSubscription503Response{}, nil
	}
	response := api.GetSubscription200JSONResponse{
		Id: record.Key.ID.String(), Status: api.SubscriptionStatus(record.Status),
		Modules: record.Modules, NotificationQueued: record.NotificationQueued,
	}
	if !record.ExpiresAt.IsZero() {
		response.ExpiresAt = &record.ExpiresAt
	}
	return response, nil
}

func (h handler) DecidePayment(
	ctx context.Context,
	req api.DecidePaymentRequestObject,
) (api.DecidePaymentResponseObject, error) {
	// This route is Superuser-only at Gateway. The internal HTTP transport
	// is private, just like Audit and the other trusted business handlers.
	actor, ok := ctx.Value(actorKey{}).(uuid.UUID)
	if !ok || actor == uuid.Nil() {
		return api.DecidePayment401Response{}, nil
	}
	user, err := uuid.Parse(req.UserId)
	if err != nil || req.Body == nil {
		return api.DecidePayment400Response{}, nil
	}
	key, err := keyFromID(user, req.Id)
	if err != nil {
		return api.DecidePayment400Response{}, nil
	}
	err = h.subscriptions.Decide(ctx, key, actor, req.Body.Approved)
	switch {
	case errors.Is(err, domain.ErrSubscriptionNotFound):
		return api.DecidePayment404Response{}, nil
	case errors.Is(err, domain.ErrInvalidTransition):
		return api.DecidePayment409Response{}, nil
	case err != nil:
		return api.DecidePayment503Response{}, nil
	default:
		return api.DecidePayment202Response{}, nil
	}
}
