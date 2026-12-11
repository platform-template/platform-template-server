package app

import (
	"context"
	"fmt"
	"uuid"

	"mealplanner/internal/mealplanner/domain"
	"mealplanner/internal/mealplanner/infra/mysql"
)

type WeeklyShortageConfirmation struct {
	ActorID, PlanID, ItemID, Revision, ListID uuid.UUID
	WeekStart                                 string
}

func validEventRoute(week string, listID uuid.UUID) bool {
	if week == "" {
		return listID != uuid.Nil()
	}
	return listID == uuid.Nil() && domain.ValidWeekStart(week)
}

func (input WeeklyShortageConfirmation) valid() bool {
	return input.ActorID != uuid.Nil() && input.PlanID != uuid.Nil() &&
		input.ItemID != uuid.Nil() && input.Revision != uuid.Nil() && domain.ValidWeekStart(input.WeekStart)
}

func (s *Service) BindWeeklyShortages(ctx context.Context, input WeeklyShortageConfirmation) error {
	if !input.valid() || input.ListID == uuid.Nil() {
		return domain.ErrInvalidItem
	}
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		item, version, err := p.Item(ctx).GetForUpdate(input.PlanID, input.ItemID)
		if err != nil {
			return err
		}
		if item == nil {
			return domain.ErrItemNotFound
		}
		if item.Data().Revision != input.Revision {
			return nil
		}
		changed, err := item.BindShoppingList(input.WeekStart, input.ListID)
		if err != nil || !changed {
			return err
		}
		return p.Item(ctx).Update(item, version)
	})
}

func (s *Service) RejectWeeklyShortages(ctx context.Context, input WeeklyShortageConfirmation) error {
	if !input.valid() || input.ListID != uuid.Nil() {
		return domain.ErrInvalidItem
	}
	return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		item, version, err := p.Item(ctx).GetForUpdate(input.PlanID, input.ItemID)
		if err != nil {
			return err
		}
		if item == nil {
			return domain.ErrItemNotFound
		}
		data := item.Data()
		if data.Revision != input.Revision {
			return nil
		}
		if data.WeekStart != input.WeekStart || data.ShoppingListID != uuid.Nil() {
			return domain.ErrInvalidItem
		}
		switch data.State {
		case domain.Cancelling, domain.Cancelled:
			// A user cancellation or replacement already compensates this revision.
			return nil
		case domain.Planning, domain.Missing, domain.Ready:
		default:
			return domain.ErrInvalidTransition
		}
		if err := s.requestCancellation(ctx, p, input.ActorID, item, version); err != nil {
			return fmt.Errorf("compensate rejected weekly shortages: %w", err)
		}
		return s.notify(
			ctx,
			input.ActorID,
			"meal_item.shopping_access_denied",
			"Не удалось запланировать блюдо",
			"Нет права редактировать недельный список покупок. Резервирование отменяется.",
			input.Revision.String()+":shopping_access_denied",
		)
	})
}
