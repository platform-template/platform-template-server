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

type Cancellation struct {
	ActorID   uuid.UUID
	RequestID string
}

type WorkflowEngine interface {
	Start(context.Context, WorkflowInput) error
	Decide(context.Context, domain.Key, PaymentDecision) error
	Cancel(context.Context, domain.Key, Cancellation) error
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
	return &SubscriptionService{
		store:          store,
		engine:         engine,
		paymentTimeout: paymentTimeout,
		term:           term,
	}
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
		Key:            key,
		RequestID:      requestid.ID(ctx),
		PaymentTimeout: s.paymentTimeout,
		Term:           s.term,
		Modules:        domain.PlanModules(),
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
	return s.engine.Decide(ctx, key, PaymentDecision{
		Approved:  approved,
		ActorID:   actor,
		RequestID: requestid.ID(ctx),
	})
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

type History struct {
	Subscriptions         []domain.Subscription
	TermSeconds           int64
	PaymentTimeoutSeconds int64
}

func (s *SubscriptionService) List(ctx context.Context, userID uuid.UUID, limit, offset int) (History, error) {
	return s.list(ctx, userID, limit, offset, false)
}

func (s *SubscriptionService) ListCurrent(ctx context.Context, userID uuid.UUID, limit, offset int) (History, error) {
	return s.list(ctx, userID, limit, offset, true)
}

func (s *SubscriptionService) list(
	ctx context.Context,
	userID uuid.UUID,
	limit, offset int,
	current bool,
) (History, error) {
	if userID == uuid.Nil() || !validPage(limit, offset) {
		return History{}, domain.ErrInvalidSubscription
	}
	var records []domain.Subscription
	err := s.store.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		var err error
		if current {
			records, err = p.Subscription(ctx).ListCurrent(userID, limit, offset)
		} else {
			records, err = p.Subscription(ctx).List(userID, limit, offset)
		}
		return err
	})
	return History{
		Subscriptions:         records,
		TermSeconds:           int64((s.term-1)/time.Second) + 1,
		PaymentTimeoutSeconds: int64((s.paymentTimeout-1)/time.Second) + 1,
	}, err
}

func validPage(limit, offset int) bool {
	return limit >= 1 && limit <= 100 && offset >= 0 && offset <= 2147483647
}

func (s *SubscriptionService) ListPending(ctx context.Context, limit, offset int) ([]domain.Subscription, error) {
	if !validPage(limit, offset) {
		return nil, domain.ErrInvalidSubscription
	}
	var records []domain.Subscription
	err := s.store.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		var err error
		records, err = p.Subscription(ctx).ListPending(limit, offset)
		return err
	})
	return records, err
}

func (s *SubscriptionService) Cancel(ctx context.Context, key domain.Key) error {
	record, err := s.Get(ctx, key)
	if err != nil {
		return err
	}
	switch record.Status {
	case domain.Cancelling, domain.Cancelled:
		return nil
	case domain.PendingPayment, domain.Activating, domain.Active:
		return s.engine.Cancel(ctx, key, Cancellation{
			ActorID:   key.UserID,
			RequestID: requestid.ID(ctx),
		})
	default:
		return domain.ErrInvalidTransition
	}
}
