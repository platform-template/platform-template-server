package domain

import (
	"errors"
	"time"
	"uuid"
)

var (
	ErrInvalidSubscription  = errors.New("invalid subscription")
	ErrSubscriptionNotFound = errors.New("subscription not found")
	ErrInvalidTransition    = errors.New("invalid subscription state transition")
)

type Status string

const (
	PendingPayment Status = "pending_payment"
	Declined       Status = "declined"
	Activating     Status = "activating"
	Active         Status = "active"
	Compensating   Status = "compensating"
	Refunded       Status = "refunded"
	Expired        Status = "expired"
	Cancelling     Status = "cancelling"
	Cancelled      Status = "cancelled"
)

type Key struct {
	UserID uuid.UUID
	ID     uuid.UUID
}

func (k Key) Valid() bool {
	return k.UserID != uuid.Nil() && k.ID != uuid.Nil()
}

type Subscription struct {
	Key                Key
	WorkflowRunID      string
	Status             Status
	ExpiresAt          time.Time
	CreatedAt          time.Time
	NotificationQueued bool
	Modules            []string
}

func NewSubscription(key Key, runID string, modules []string) (Subscription, error) {
	if !key.Valid() || runID == "" || len(modules) == 0 {
		return Subscription{}, ErrInvalidSubscription
	}
	return Subscription{
		Key:           key,
		WorkflowRunID: runID,
		Status:        PendingPayment,
		Modules:       append([]string(nil), modules...),
	}, nil
}

// Transition is idempotent for an already-applied activity. Only activation
// establishes expiration; subsequent transitions cannot extend the term.
func (s *Subscription) Transition(next Status, expiration time.Time) (bool, error) {
	if next == s.Status {
		if next == Activating && !s.ExpiresAt.Equal(expiration) {
			return false, ErrInvalidTransition
		}
		return false, nil
	}
	switch s.Status {
	case PendingPayment:
		if next != Activating && next != Declined && next != Expired && next != Cancelled {
			return false, ErrInvalidTransition
		}
	case Activating:
		if next != Active && next != Compensating {
			return false, ErrInvalidTransition
		}
	case Compensating:
		if next != Refunded {
			return false, ErrInvalidTransition
		}
	case Active:
		if next != Expired && next != Cancelling {
			return false, ErrInvalidTransition
		}
	case Cancelling:
		if next != Cancelled {
			return false, ErrInvalidTransition
		}
	default:
		return false, ErrInvalidTransition
	}
	if next == Activating {
		if expiration.IsZero() {
			return false, ErrInvalidTransition
		}
		s.ExpiresAt = expiration.UTC().Truncate(time.Microsecond)
	}
	s.Status = next
	return true, nil
}

// The demo plan is fixed server-side. Clients cannot select privileges.
func PlanModules() []string {
	return []string{"inventory", "mealplanner", "recipes", "shopping"}
}

type Repository interface {
	Create(Subscription) (bool, error)
	Find(Key) (*Subscription, error)
	List(uuid.UUID, int, int) ([]Subscription, error)
	Lock(Key) (*Subscription, error)
	Update(Subscription) error
}
