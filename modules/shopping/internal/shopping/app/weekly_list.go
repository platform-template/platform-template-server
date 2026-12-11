package app

import (
	"context"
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

	var listID uuid.UUID
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		listID, err = p.List(ctx).EnsureWeekly(candidate, planID, weekStart)
		if err != nil {
			return err
		}
		if listID == candidate.ID() {
			if err := s.createOwner(ctx, p, listID, actorID); err != nil {
				return err
			}
			return s.recordListAudit(ctx, actorID, candidate, "shopping_list.created")
		}

		// Check the local ACL while holding the same resource lock used by membership changes.
		grants, err := lockMembers(ctx, p, listID)
		if err != nil {
			return err
		}
		actor, _, _ := findGrants(grants, actorID, uuid.Nil())
		if actor == nil || !actor.Role().Allows(domain.Editor) {
			return domain.ErrAccessDenied
		}
		return nil
	})
	if err != nil {
		return uuid.Nil(), fmt.Errorf("get or create weekly shopping list: %w", err)
	}
	return listID, nil
}
