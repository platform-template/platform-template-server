package app

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"shopping/internal/shopping/domain"

	"github.com/stretchr/testify/require"
)

type productChecker struct {
	exists bool
	err    error
	id     uuid.UUID
}

type inventoryAccessChecker struct {
	allowed     bool
	err         error
	userID      uuid.UUID
	inventoryID uuid.UUID
}

type resourceOwnerRegistrar struct {
	err error
}

type shoppingListAccessChecker struct {
	allowed bool
	err     error
	userID  uuid.UUID
	listID  uuid.UUID
}

func (c *shoppingListAccessChecker) CanEditShoppingList(_ context.Context, userID, listID uuid.UUID) (bool, error) {
	c.userID, c.listID = userID, listID
	return c.allowed, c.err
}

func (c *shoppingListAccessChecker) CanViewShoppingList(ctx context.Context, userID, listID uuid.UUID) (bool, error) {
	return c.CanEditShoppingList(ctx, userID, listID)
}

func (*shoppingListAccessChecker) ListShoppingLists(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

func (r resourceOwnerRegistrar) RegisterOwner(context.Context, uuid.UUID, uuid.UUID) error {
	return r.err
}

func (c *inventoryAccessChecker) CanEditInventory(_ context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	c.userID = userID
	c.inventoryID = inventoryID
	return c.allowed, c.err
}

func (c *productChecker) ProductExists(_ context.Context, id uuid.UUID) (bool, error) {
	c.id = id
	return c.exists, c.err
}

func TestCreateManualDemandRejectsUnknownProductBeforeUnitOfWork(t *testing.T) {
	checker := &productChecker{}
	service := NewProductCheckingService(NewService(nil, nil), checker)
	productID := uuid.New()
	_, err := service.CreateManualDemand(t.Context(), uuid.New(), uuid.New(), productID, 500)
	require.ErrorIs(t, err, domain.ErrInvalidDemand)
	require.Equal(t, productID, checker.id)
}

func TestCreateManualDemandReturnsProductLookupFailure(t *testing.T) {
	lookupErr := errors.New("inventory unavailable")
	service := NewProductCheckingService(NewService(nil, nil), &productChecker{err: lookupErr})
	_, err := service.CreateManualDemand(t.Context(), uuid.New(), uuid.New(), uuid.New(), 500)
	require.ErrorIs(t, err, lookupErr)
}

func TestConfirmPurchaseRejectsInventoryWithoutEditorAccessBeforeUnitOfWork(t *testing.T) {
	checker := &inventoryAccessChecker{}
	service := NewInventoryAccessCheckingService(NewService(nil, nil), checker)
	owner, inventoryID := uuid.New(), uuid.New()

	err := service.ConfirmPurchase(t.Context(), owner, uuid.New(), uuid.New(), uuid.New(), inventoryID, 1)

	require.ErrorIs(t, err, domain.ErrInventoryAccess)
	require.Equal(t, owner, checker.userID)
	require.Equal(t, inventoryID, checker.inventoryID)
}

func TestCreateListStopsWhenAccessRegistrationFails(t *testing.T) {
	registrationErr := errors.New("access unavailable")
	service := NewAccessRegisteringService(
		NewService(nil, nil),
		resourceOwnerRegistrar{err: registrationErr},
	)

	_, err := service.CreateList(t.Context(), uuid.New(), "Groceries")

	require.ErrorIs(t, err, registrationErr)
}

func TestRecordShortagesRejectsListWithoutEditorAccessBeforeUnitOfWork(t *testing.T) {
	checker := &shoppingListAccessChecker{}
	service := NewAccessCheckingService(NewService(nil, nil), checker)
	actorID, listID := uuid.New(), uuid.New()

	err := service.RecordShortages(t.Context(), AllocationResult{
		ActorID: actorID,
		ListID:  listID,
		Source: domain.Source{
			MealPlanID: uuid.New(), MealItemID: uuid.New(), Revision: uuid.New(),
		},
		Version: 1,
	})

	require.ErrorIs(t, err, domain.ErrListNotFound)
	require.Equal(t, actorID, checker.userID)
	require.Equal(t, listID, checker.listID)
}
