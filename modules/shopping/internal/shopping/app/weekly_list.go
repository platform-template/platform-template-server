package app

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"shopping/internal/shopping/domain"
	"shopping/internal/shopping/infra/mysql"
)

func (s *Service) GetOrCreateWeeklyList(
	ctx context.Context,
	actorID, planID uuid.UUID,
	weekStart string,
) (uuid.UUID, error) {
	var listID uuid.UUID
	var denied bool
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		var err error
		listID, err = s.ensureWeeklyList(ctx, p, actorID, planID, weekStart)
		if errors.Is(err, domain.ErrAccessDenied) {
			denied = true
			return nil
		}
		return err
	})
	if err != nil {
		return uuid.Nil(), fmt.Errorf("get or create weekly shopping list: %w", err)
	}
	if denied {
		return uuid.Nil(), domain.ErrAccessDenied
	}
	return listID, nil
}

func (s *Service) ensureWeeklyList(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	actorID, planID uuid.UUID,
	weekStart string,
) (uuid.UUID, error) {
	if actorID == uuid.Nil() || planID == uuid.Nil() {
		return uuid.Nil(), domain.ErrInvalidList
	}
	name, err := domain.WeeklyListName(weekStart)
	if err != nil {
		return uuid.Nil(), err
	}
	candidate, err := domain.NewList(uuid.New(), name)
	if err != nil {
		return uuid.Nil(), err
	}

	if err := s.refreshPlanAccess(ctx, p, planID, actorID); err != nil {
		return uuid.Nil(), err
	}
	listID, err := p.List(ctx).EnsureWeekly(candidate, planID, weekStart)
	if err != nil {
		return uuid.Nil(), err
	}
	if listID == candidate.ID() {
		if err := s.recordListAudit(ctx, actorID, candidate, "shopping_list.created"); err != nil {
			return uuid.Nil(), err
		}
	}
	return listID, nil
}
