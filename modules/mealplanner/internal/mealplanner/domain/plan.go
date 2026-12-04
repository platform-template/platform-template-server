package domain

import (
	"errors"
	"strings"
	"uuid"
)

var (
	ErrInvalidPlan  = errors.New("invalid meal plan")
	ErrPlanNotFound = errors.New("meal plan not found")
)

type Plan struct {
	id   uuid.UUID
	name string
}

func NewPlan(id uuid.UUID, name string) (*Plan, error) {
	if id == uuid.Nil() || strings.TrimSpace(name) == "" {
		return nil, ErrInvalidPlan
	}
	return &Plan{id: id, name: name}, nil
}

func (p *Plan) ID() uuid.UUID { return p.id }
func (p *Plan) Name() string  { return p.name }
func (p *Plan) Rename(name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrInvalidPlan
	}
	p.name = name
	return nil
}
