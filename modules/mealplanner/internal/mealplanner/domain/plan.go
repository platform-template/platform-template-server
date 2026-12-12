package domain

import (
	"errors"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" //nolint:revive
	"uuid"
)

var (
	ErrInvalidPlan  = errors.New("invalid meal plan")
	ErrPlanNotFound = errors.New("meal plan not found")
)

type Plan struct {
	id           uuid.UUID
	name         string
	inventoryIDs []uuid.UUID
	timeZone     string
}

func NewPlan(id uuid.UUID, name string) (*Plan, error) {
	return NewPlanWithSettings(id, name, nil, "UTC")
}

func NewPlanWithSettings(id uuid.UUID, name string, inventoryIDs []uuid.UUID, timeZone string) (*Plan, error) {
	if id == uuid.Nil() || strings.TrimSpace(name) == "" {
		return nil, ErrInvalidPlan
	}
	if timeZone == "" || timeZone == "Local" || len(timeZone) > 255 || (inventoryIDs != nil && len(inventoryIDs) == 0) {
		return nil, ErrInvalidPlan
	}
	if _, err := time.LoadLocation(timeZone); err != nil {
		return nil, ErrInvalidPlan
	}
	plan := &Plan{
		id:       id,
		name:     name,
		timeZone: timeZone,
	}
	if inventoryIDs != nil {
		if err := plan.SetInventories(inventoryIDs); err != nil {
			return nil, err
		}
	}
	return plan, nil
}

func (p *Plan) InventoryIDs() []uuid.UUID {
	return append(make([]uuid.UUID, 0, len(p.inventoryIDs)), p.inventoryIDs...)
}

func (p *Plan) TimeZone() string { return p.timeZone }

func (p *Plan) SetInventories(ids []uuid.UUID) error {
	if len(ids) == 0 {
		p.inventoryIDs = nil
		return nil
	}
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if id == uuid.Nil() {
			return ErrInvalidPlan
		}
		if _, exists := seen[id]; exists {
			return ErrInvalidPlan
		}
		seen[id] = struct{}{}
	}
	p.inventoryIDs = slices.Clone(ids)
	return nil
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
