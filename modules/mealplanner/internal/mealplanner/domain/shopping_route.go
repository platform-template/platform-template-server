package domain

import (
	"time"
	"uuid"
)

func ValidWeekStart(week string) bool {
	monday, err := time.Parse(time.DateOnly, week)
	return err == nil && monday.Format(time.DateOnly) == week &&
		monday.Weekday() == time.Monday && monday.Year() >= 1000 && monday.AddDate(0, 0, 6).Year() <= 9999
}

// The route is immutable for a revision; the physical list is bound asynchronously.
func (d ItemData) EventShoppingListID() string {
	if d.WeekStart != "" || d.ShoppingListID == uuid.Nil() {
		return ""
	}
	return d.ShoppingListID.String()
}

func (d ItemData) MatchesShoppingRoute(week string, listID uuid.UUID) bool {
	if d.WeekStart != week {
		return false
	}
	if week != "" {
		return listID == uuid.Nil()
	}
	return listID != uuid.Nil() && d.ShoppingListID == listID
}

func (i *Item) BindShoppingList(week string, listID uuid.UUID) (bool, error) {
	if week == "" || i.data.WeekStart != week || listID == uuid.Nil() {
		return false, ErrInvalidItem
	}
	if i.data.ShoppingListID == listID {
		return false, nil
	}
	if i.data.ShoppingListID != uuid.Nil() {
		return false, ErrInvalidItem
	}
	switch i.data.State {
	case Planning, Missing, Ready, Completing, Completed:
		i.data.ShoppingListID = listID
		return true, nil
	default:
		return false, nil
	}
}
