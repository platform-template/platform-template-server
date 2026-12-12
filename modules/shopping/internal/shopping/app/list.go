package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"uuid"

	auditevents "audit/api/events"
	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/mysql"
)

const auditListTarget = "shopping_list"

func (s *Service) recordListAudit(ctx context.Context, actor uuid.UUID, plan *domain.List, action string) error {
	if s.dispatcherFactory == nil {
		return errors.New("event dispatcher is not configured")
	}
	metadata, err := json.Marshal(map[string]string{"name": plan.Name()})
	if err != nil {
		return fmt.Errorf("encode plan audit metadata: %w", err)
	}
	return s.dispatcherFactory.NewDispatcher(ctx).Dispatch(&auditevents.AuditRecordRequested{
		ActorId:      actor.String(),
		Action:       action,
		TargetType:   auditListTarget,
		TargetId:     plan.ID().String(),
		MetadataJson: metadata,
	})
}

func (s *Service) CreateList(ctx context.Context, owner uuid.UUID, name string) (*domain.List, error) {
	if owner == uuid.Nil() {
		return nil, domain.ErrInvalidList
	}
	plan, err := domain.NewList(uuid.New(), name)
	if err != nil {
		return nil, err
	}
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		if err := provider.List(ctx).Create(plan); err != nil {
			return err
		}
		if err := s.createOwner(ctx, provider, plan.ID(), owner); err != nil {
			return err
		}
		return s.recordListAudit(ctx, owner, plan, "shopping_list.created")
	})
	if err != nil {
		return nil, fmt.Errorf("create shopping list: %w", err)
	}
	return plan, nil
}

func (s *Service) ListLists(ctx context.Context, owner uuid.UUID) ([]*domain.List, error) {
	items, _, err := s.ListListsWithRoles(ctx, owner)
	return items, err
}

func (s *Service) ListListsWithRoles(
	ctx context.Context,
	owner uuid.UUID,
) ([]*domain.List, map[uuid.UUID]string, error) {
	if owner == uuid.Nil() {
		return nil, nil, domain.ErrInvalidList
	}
	plans := make([]*domain.List, 0)
	roles := make(map[uuid.UUID]string)
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		grants, err := provider.Grant(ctx).ListEffectiveByUser(owner)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(grants))
		for _, grant := range grants {
			ids = append(ids, grant.ResourceID())
			roles[grant.ResourceID()] = string(grant.Role())
		}
		plans, err = provider.List(ctx).ListByIDs(ids)
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list shopping lists: %w", err)
	}
	return plans, roles, nil
}

func (s *Service) GetList(ctx context.Context, owner, planID uuid.UUID) (*domain.List, error) {
	if owner == uuid.Nil() || planID == uuid.Nil() {
		return nil, domain.ErrInvalidList
	}
	var plan *domain.List
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		var err error
		plan, err = s.getList(ctx, provider, owner, planID, domain.Viewer)
		if err != nil {
			return err
		}
		if plan == nil {
			return domain.ErrListNotFound
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("get shopping list: %w", err)
	}
	return plan, nil
}

func (s *Service) RenameList(ctx context.Context, owner, planID uuid.UUID, name string) error {
	if owner == uuid.Nil() || planID == uuid.Nil() {
		return domain.ErrInvalidList
	}
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(provider *mysql.RepositoryProvider) error {
		var plan *domain.List
		var err error
		plan, err = s.getList(ctx, provider, owner, planID, domain.Editor)
		if err != nil {
			return err
		}
		if plan == nil {
			return domain.ErrListNotFound
		}
		if plan.Name() == name {
			return nil
		}
		if err := plan.Rename(name); err != nil {
			return err
		}
		if err := provider.List(ctx).Update(plan); err != nil {
			return err
		}
		return s.recordListAudit(ctx, owner, plan, "shopping_list.renamed")
	})
	if err != nil {
		return fmt.Errorf("rename shopping list: %w", err)
	}
	return nil
}

func (s *Service) ListWeeklyLists(ctx context.Context, planID uuid.UUID) ([]*domain.List, error) {
	if planID == uuid.Nil() {
		return nil, domain.ErrInvalidList
	}
	var lists []*domain.List
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		var err error
		lists, err = p.List(ctx).ListWeeklyLists(planID)
		return err
	})
	return lists, err
}
