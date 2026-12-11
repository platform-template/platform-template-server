package public

import (
	"context"
	"errors"
	"uuid"

	api "subscription/api/server/publicapi"
	"subscription/internal/subscription/app"
	"subscription/internal/subscription/domain"
)

func keyFromID(user uuid.UUID, raw string) (domain.Key, error) {
	id, err := uuid.Parse(raw)
	key := domain.Key{
		UserID: user,
		ID:     id,
	}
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
	return api.GetSubscription200JSONResponse(subscriptionView(*record)), nil
}

func (h handler) DecidePayment(
	ctx context.Context,
	req api.DecidePaymentRequestObject,
) (api.DecidePaymentResponseObject, error) {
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

func subscriptionView(record domain.Subscription) api.Subscription {
	response := api.Subscription{
		Id:                 record.Key.ID.String(),
		Status:             api.SubscriptionStatus(record.Status),
		Modules:            record.Modules,
		NotificationQueued: record.NotificationQueued,
	}
	if !record.ExpiresAt.IsZero() {
		response.ExpiresAt = &record.ExpiresAt
	}
	if !record.CreatedAt.IsZero() {
		response.CreatedAt = &record.CreatedAt
	}
	return response
}

func (h handler) list(
	ctx context.Context,
	user uuid.UUID,
	limit, offset *int,
	current bool,
) (api.SubscriptionList, error) {
	pageSize, pageOffset := 50, 0
	if limit != nil {
		pageSize = *limit
	}
	if offset != nil {
		pageOffset = *offset
	}
	var history app.History
	var err error
	if current {
		history, err = h.subscriptions.ListCurrent(ctx, user, pageSize, pageOffset)
	} else {
		history, err = h.subscriptions.List(ctx, user, pageSize, pageOffset)
	}
	if err != nil {
		return api.SubscriptionList{}, err
	}
	records := make([]api.Subscription, 0, len(history.Subscriptions))
	for _, record := range history.Subscriptions {
		records = append(records, subscriptionView(record))
	}
	return api.SubscriptionList{
		Subscriptions:         records,
		TermSeconds:           history.TermSeconds,
		PaymentTimeoutSeconds: history.PaymentTimeoutSeconds,
	}, nil
}

func (h handler) ListSubscriptions(
	ctx context.Context,
	req api.ListSubscriptionsRequestObject,
) (api.ListSubscriptionsResponseObject, error) {
	actor, ok := ctx.Value(actorKey{}).(uuid.UUID)
	if !ok || actor == uuid.Nil() {
		return api.ListSubscriptions401Response{}, nil
	}
	result, err := h.list(
		ctx,
		actor,
		req.Params.Limit,
		req.Params.Offset,
		req.Params.Current != nil && *req.Params.Current,
	)
	switch {
	case errors.Is(err, domain.ErrInvalidSubscription):
		return api.ListSubscriptions400Response{}, nil
	case err != nil:
		return api.ListSubscriptions503Response{}, nil
	default:
		return api.ListSubscriptions200JSONResponse(result), nil
	}
}

func (h handler) ListUserSubscriptions(
	ctx context.Context,
	req api.ListUserSubscriptionsRequestObject,
) (api.ListUserSubscriptionsResponseObject, error) {
	actor, ok := ctx.Value(actorKey{}).(uuid.UUID)
	if !ok || actor == uuid.Nil() {
		return api.ListUserSubscriptions401Response{}, nil
	}
	user, err := uuid.Parse(req.UserId)
	if err != nil {
		return api.ListUserSubscriptions400Response{}, nil
	}
	result, err := h.list(ctx, user, req.Params.Limit, req.Params.Offset, false)
	switch {
	case errors.Is(err, domain.ErrInvalidSubscription):
		return api.ListUserSubscriptions400Response{}, nil
	case err != nil:
		return api.ListUserSubscriptions503Response{}, nil
	default:
		return api.ListUserSubscriptions200JSONResponse(result), nil
	}
}

func (h handler) CancelSubscription(
	ctx context.Context,
	req api.CancelSubscriptionRequestObject,
) (api.CancelSubscriptionResponseObject, error) {
	actor, ok := ctx.Value(actorKey{}).(uuid.UUID)
	if !ok || actor == uuid.Nil() {
		return api.CancelSubscription401Response{}, nil
	}
	key, err := keyFromID(actor, req.Id)
	if err != nil {
		return api.CancelSubscription400Response{}, nil
	}
	err = h.subscriptions.Cancel(ctx, key)
	switch {
	case errors.Is(err, domain.ErrSubscriptionNotFound):
		return api.CancelSubscription404Response{}, nil
	case errors.Is(err, domain.ErrInvalidTransition):
		return api.CancelSubscription409Response{}, nil
	case err != nil:
		return api.CancelSubscription503Response{}, nil
	default:
		return api.CancelSubscription202Response{}, nil
	}
}

func (h handler) ListSubscriptionRequests(
	ctx context.Context,
	req api.ListSubscriptionRequestsRequestObject,
) (api.ListSubscriptionRequestsResponseObject, error) {
	actor, ok := ctx.Value(actorKey{}).(uuid.UUID)
	if !ok || actor == uuid.Nil() {
		return api.ListSubscriptionRequests401Response{}, nil
	}
	limit, offset := 50, 0
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	if req.Params.Offset != nil {
		offset = *req.Params.Offset
	}
	records, err := h.subscriptions.ListPending(ctx, limit, offset)
	if errors.Is(err, domain.ErrInvalidSubscription) {
		return api.ListSubscriptionRequests400Response{}, nil
	}
	if err != nil {
		return api.ListSubscriptionRequests503Response{}, nil
	}
	requests := make([]api.SubscriptionRequest, 0, len(records))
	for _, record := range records {
		requests = append(requests, api.SubscriptionRequest{
			UserId:       record.Key.UserID.String(),
			Subscription: subscriptionView(record),
		})
	}
	return api.ListSubscriptionRequests200JSONResponse{
		Requests: requests,
	}, nil
}
