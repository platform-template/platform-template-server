package domain

import (
	"errors"
	"strings"
	"uuid"
)

var (
	ErrInvalidList  = errors.New("invalid shopping list")
	ErrListNotFound = errors.New("shopping list not found")
)

type List struct {
	id           uuid.UUID
	name         string
	completed    bool
	weeklyPlanID uuid.UUID
}

func NewList(id uuid.UUID, name string) (*List, error) {
	if id == uuid.Nil() || strings.TrimSpace(name) == "" {
		return nil, ErrInvalidList
	}
	return &List{
		id:   id,
		name: name,
	}, nil
}
func RestoreList(id uuid.UUID, name string, completed bool) (*List, error) {
	list, err := NewList(id, name)
	if err != nil {
		return nil, err
	}
	list.completed = completed
	return list, nil
}

func (l *List) WeeklyPlanID() uuid.UUID {
	return l.weeklyPlanID
}

func (l *List) BindWeeklyPlan(planID uuid.UUID) {
	l.weeklyPlanID = planID
}

func (l *List) Completed() bool {
	return l.completed
}

func (l *List) ID() uuid.UUID { return l.id }
func (l *List) Name() string  { return l.name }
func (l *List) Rename(name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrInvalidList
	}
	l.name = name
	return nil
}

type ListRepository interface {
	Create(*List) error
	EnsureWeekly(candidate *List, planID uuid.UUID, weekStart string) (uuid.UUID, error)
	GetByID(listID uuid.UUID) (*List, error)
	ListByIDs([]uuid.UUID) ([]*List, error)
	ListWeeklyLists(uuid.UUID) ([]*List, error)
	Update(*List) error
}
