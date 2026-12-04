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
	id   uuid.UUID
	name string
}

func NewList(id uuid.UUID, name string) (*List, error) {
	if id == uuid.Nil() || strings.TrimSpace(name) == "" {
		return nil, ErrInvalidList
	}
	return &List{id: id, name: name}, nil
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
	GetByID(listID uuid.UUID) (*List, error)
	ListByIDs([]uuid.UUID) ([]*List, error)
	Update(*List) error
}
