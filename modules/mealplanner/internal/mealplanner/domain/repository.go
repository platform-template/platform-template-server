package domain

import (
	"errors"
	"time"
	"uuid"
)

var ErrConcurrentUpdate = errors.New("meal item was modified concurrently")

type PlanRepository interface {
	Create(*Plan) error
	GetByID(planID uuid.UUID) (*Plan, error)
	ListByIDs([]uuid.UUID) ([]*Plan, error)
	Update(*Plan) error
	AdvanceAccessVersion(uuid.UUID) (uint64, error)
	GetAccessVersion(uuid.UUID) (uint64, error)
	ListUnpublishedAccessIDs() ([]uuid.UUID, error)
}

type ItemRepository interface {
	Create(*Item) error
	FindPlanID(itemID uuid.UUID) (uuid.UUID, error)
	Get(planID, itemID uuid.UUID) (*Item, uint64, error)
	GetForUpdate(planID, itemID uuid.UUID) (*Item, uint64, error)
	List(planID uuid.UUID, from, to time.Time) ([]*Item, error)
	Update(*Item, uint64) error
}
