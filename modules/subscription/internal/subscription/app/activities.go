package app

import (
	"context"
	"encoding/json"
	"time"
	"uuid"

	auditevents "audit/api/events"
	notificationsevents "notifications/api/events"
	"subscription/internal/subscription/domain"
	"subscription/internal/subscription/infra/mysql"

	"github.com/distributed-programming-2026/lib/requestid"
)

type CreateInput struct {
	WorkflowInput
	RunID string
}

type TransitionInput struct {
	Key       domain.Key
	RunID     string
	Status    domain.Status
	ExpiresAt time.Time
	RequestID string
	ActorID   uuid.UUID
}

type EntitlementInput struct {
	Key       domain.Key
	Modules   []string
	ExpiresAt time.Time
	RequestID string
}

type Entitlements interface {
	Grant(context.Context, EntitlementInput) error
	Revoke(context.Context, domain.Key) error
}

type Activities struct {
	store        *Service
	entitlements Entitlements
}

func NewActivities(store *Service, entitlements Entitlements) *Activities {
	return &Activities{store: store, entitlements: entitlements}
}

func (a *Activities) Create(ctx context.Context, input CreateInput) (bool, error) {
	ctx = requestid.With(ctx, input.RequestID)
	record, err := domain.NewSubscription(input.Key, input.RunID, input.Modules)
	if err != nil {
		return false, err
	}
	var ownsRun bool
	err = a.store.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		repo := p.Subscription(ctx)
		created, err := repo.Create(record)
		if err != nil {
			return err
		}
		stored, err := repo.Lock(input.Key)
		if err != nil {
			return err
		}
		ownsRun = stored != nil && stored.WorkflowRunID == input.RunID
		if ownsRun && created {
			return a.audit(ctx, record, record.Key.UserID)
		}
		return nil
	})
	return ownsRun, err
}

func (a *Activities) Transition(ctx context.Context, input TransitionInput) error {
	ctx = requestid.With(ctx, input.RequestID)
	return a.store.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		repo := p.Subscription(ctx)
		record, err := repo.Lock(input.Key)
		if err != nil {
			return err
		}
		if record == nil || record.WorkflowRunID != input.RunID {
			return domain.ErrSubscriptionNotFound
		}
		changed, err := record.Transition(input.Status, input.ExpiresAt)
		if err != nil || !changed {
			return err
		}
		if err := repo.Update(*record); err != nil {
			return err
		}
		return a.audit(ctx, *record, input.ActorID)
	})
}

func (a *Activities) Grant(ctx context.Context, input EntitlementInput) error {
	return a.entitlements.Grant(requestid.With(ctx, input.RequestID), input)
}

func (a *Activities) Revoke(ctx context.Context, input EntitlementInput) error {
	return a.entitlements.Revoke(requestid.With(ctx, input.RequestID), input.Key)
}

// Notification and the durable marker commit together. Activity retries
// cannot queue another notification after a successful transaction.
func (a *Activities) Notify(ctx context.Context, input TransitionInput) error {
	ctx = requestid.With(ctx, input.RequestID)
	return a.store.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		repo := p.Subscription(ctx)
		record, err := repo.Lock(input.Key)
		if err != nil {
			return err
		}
		if record == nil || record.WorkflowRunID != input.RunID {
			return domain.ErrSubscriptionNotFound
		}
		if record.Status != domain.Active || record.NotificationQueued {
			return nil
		}
		if err := a.store.dispatcherFactory.NewDispatcher(ctx).Dispatch(&notificationsevents.NotificationRequested{
			UserId: input.Key.UserID.String(), Kind: "subscription.activated",
			Title: "Подписка активирована", Body: "Доступ к модулям открыт.",
			IdempotencyKey: "subscription:" + input.Key.UserID.String() + ":" + input.Key.ID.String() + ":active",
		}); err != nil {
			return err
		}
		record.NotificationQueued = true
		return repo.Update(*record)
	})
}

func (a *Activities) audit(ctx context.Context, record domain.Subscription, actor uuid.UUID) error {
	metadata, err := json.Marshal(map[string]any{"status": record.Status, "userId": record.Key.UserID.String()})
	if err != nil {
		return err
	}
	return a.store.dispatcherFactory.NewDispatcher(ctx).Dispatch(&auditevents.AuditRecordRequested{
		ActorId: actor.String(), Action: "subscription." + string(record.Status),
		TargetType: "subscription", TargetId: record.Key.ID.String(), MetadataJson: metadata,
	})
}
