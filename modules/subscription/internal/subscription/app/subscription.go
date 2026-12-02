package app

import (
	"context"
	"time"
	"uuid"

	"subscription/internal/subscription/domain"
	"subscription/internal/subscription/infra/mysql"

	"github.com/distributed-programming-2026/lib/requestid"
)

type WorkflowInput struct {
	Key            domain.Key
	RequestID      string
	PaymentTimeout time.Duration
	Term           time.Duration
	Modules        []string
}

type PaymentDecision struct {
	Approved  bool
	ActorID   uuid.UUID
	RequestID string
}

type WorkflowEngine interface {
	Start(context.Context, WorkflowInput) error
	Decide(context.Context, domain.Key, PaymentDecision) error
}

type SubscriptionService struct {
	store          *Service
	engine         WorkflowEngine
	paymentTimeout time.Duration
	term           time.Duration
}

func NewSubscriptionService(
	store *Service,
	engine WorkflowEngine,
	paymentTimeout, term time.Duration,
) *SubscriptionService {
	return &SubscriptionService{store: store, engine: engine, paymentTimeout: paymentTimeout, term: term}
}

func (s *SubscriptionService) Start(ctx context.Context, key domain.Key) error {
	if !key.Valid() {
		return domain.ErrInvalidSubscription
	}
	existing, err := s.store.FindSubscription(ctx, key)
	if err != nil || existing != nil {
		return err
	}
	return s.engine.Start(ctx, WorkflowInput{
		Key: key, RequestID: requestid.ID(ctx), PaymentTimeout: s.paymentTimeout,
		Term: s.term, Modules: domain.PlanModules(),
	})
}

func (s *SubscriptionService) Get(ctx context.Context, key domain.Key) (*domain.Subscription, error) {
	if !key.Valid() {
		return nil, domain.ErrInvalidSubscription
	}
	result, err := s.store.FindSubscription(ctx, key)
	if err == nil && result == nil {
		return nil, domain.ErrSubscriptionNotFound
	}
	return result, err
}

func (s *SubscriptionService) Decide(ctx context.Context, key domain.Key, actor uuid.UUID, approved bool) error {
	if actor == uuid.Nil() {
		return domain.ErrInvalidSubscription
	}
	record, err := s.Get(ctx, key)
	if err != nil {
		return err
	}
	if record.Status != domain.PendingPayment {
		return domain.ErrInvalidTransition
	}
	return s.engine.Decide(ctx, key, PaymentDecision{Approved: approved, ActorID: actor, RequestID: requestid.ID(ctx)})
}

func (s *Service) FindSubscription(ctx context.Context, key domain.Key) (*domain.Subscription, error) {
	var result *domain.Subscription
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		var err error
		result, err = p.Subscription(ctx).Find(key)
		return err
	})
	return result, err
}
