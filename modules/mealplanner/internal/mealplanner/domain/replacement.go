package domain

import (
	"slices"
	"uuid"
)

// SameDefinition ignores scheduling time and the generated revision. Ingredient
// order is immaterial to the existing reservations.
func (i *Item) SameDefinition(next *Item) bool {
	a, b := i.data, next.data
	return a.Kind == b.Kind && a.RecipeID == b.RecipeID && a.RecipeName == b.RecipeName &&
		a.RecipeDescription == b.RecipeDescription && a.RecipeInstructions == b.RecipeInstructions &&
		a.Servings == b.Servings && a.ShoppingListID == b.ShoppingListID &&
		slices.Equal(a.InventoryIDs, b.InventoryIDs) && sameIngredients(a.Ingredients, b.Ingredients)
}

func sameIngredients(a, b []Ingredient) bool {
	if len(a) != len(b) {
		return false
	}
	quantities := make(map[uuid.UUID]int64, len(a))
	for _, ingredient := range a {
		quantities[ingredient.ProductID] = ingredient.Quantity
	}
	for _, ingredient := range b {
		if quantities[ingredient.ProductID] != ingredient.Quantity {
			return false
		}
	}
	return true
}

func (i *Item) RequestReplacement(actor uuid.UUID, next *Item) (bool, error) {
	if actor == uuid.Nil() || next == nil || next.data.PlanID != i.data.PlanID ||
		next.data.Revision == i.data.Revision || next.data.State != Planning {
		return false, ErrInvalidItem
	}
	if i.data.State == Cancelling && i.data.PendingReplacement != nil {
		pending := &Item{data: i.data.PendingReplacement.Data}
		if pending.SameDefinition(next) && pending.data.ScheduledAt.Equal(next.data.ScheduledAt) {
			return false, nil
		}
		return false, ErrConcurrentUpdate
	}
	if err := i.RequestCancellation(); err != nil {
		return false, err
	}
	data := next.Data()
	data.ID = i.data.ID
	i.data.RetryRequested = true
	i.data.PendingReplacement = &ItemReplacement{ActorID: actor, Data: data}
	return true, nil
}

func (i *Item) restoreReplacement(data ItemData) error {
	if data.PendingReplacement != nil {
		replacement := data.PendingReplacement
		next := replacement.Data
		if data.State != Cancelling || !data.RetryRequested || replacement.ActorID == uuid.Nil() ||
			next.ID != data.ID || next.PlanID != data.PlanID || next.Revision == data.Revision ||
			next.PendingReplacement != nil || next.State != Planning || next.ReservationVersion != 0 ||
			len(next.Allocations) != 0 || len(next.Shortages) != 0 || next.RetryRequested ||
			next.InventoryCancellationConfirmed || next.ShoppingCancellationConfirmed {
			return ErrInvalidItem
		}
		prepared, err := NewItem(next)
		if err != nil {
			return err
		}
		i.data.PendingReplacement = &ItemReplacement{ActorID: replacement.ActorID, Data: prepared.Data()}
	}
	return nil
}
