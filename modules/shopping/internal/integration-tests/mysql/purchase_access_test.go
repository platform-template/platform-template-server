package mysql_tests

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"shopping/internal/shopping/app"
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

func (c *inventoryAccessChecker) CanEditInventory(_ context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	c.userID = userID
	c.inventoryID = inventoryID
	return c.allowed, c.err
}

func (c *productChecker) ProductExists(_ context.Context, id uuid.UUID) (bool, error) {
	c.id = id
	return c.exists, c.err
}

func TestCreateManualDemandRejectsUnknownProductWithoutMutation(t *testing.T) {
	checker := &productChecker{}
	f := newFixture(t)
	owner := uuid.New()
	listID := f.createList(t, owner)
	service := app.NewProductCheckingService(f.service, checker)
	productID := uuid.New()
	_, err := service.CreateManualDemand(t.Context(), owner, listID, productID, 500)
	require.ErrorIs(t, err, domain.ErrInvalidDemand)
	require.Equal(t, productID, checker.id)
	demands, err := service.ListDemands(t.Context(), owner, listID)
	require.NoError(t, err)
	require.Empty(t, demands)
}

func TestCreateManualDemandReturnsProductLookupFailure(t *testing.T) {
	lookupErr := errors.New("inventory unavailable")
	f := newFixture(t)
	owner := uuid.New()
	listID := f.createList(t, owner)
	service := app.NewProductCheckingService(f.service, &productChecker{err: lookupErr})
	_, err := service.CreateManualDemand(t.Context(), owner, listID, uuid.New(), 500)
	require.ErrorIs(t, err, lookupErr)
}

func TestConfirmPurchaseRejectsInventoryWithoutEditorAccessWithoutMutation(t *testing.T) {
	checker := &inventoryAccessChecker{}
	f := newFixture(t)
	owner, inventoryID := uuid.New(), uuid.New()
	listID := f.createList(t, owner)
	service := app.NewInventoryAccessCheckingService(f.service, checker)

	err := service.ConfirmPurchase(t.Context(), owner, listID, uuid.New(), uuid.New(), inventoryID, 1)

	require.ErrorIs(t, err, domain.ErrInventoryAccess)
	require.Equal(t, owner, checker.userID)
	require.Equal(t, inventoryID, checker.inventoryID)
}

func TestOutsiderCannotReachLinkedInventoryAccessCheck(t *testing.T) {
	f := newFixture(t)
	owner, outsider := uuid.New(), uuid.New()
	listID := f.createList(t, owner)
	checker := &inventoryAccessChecker{}
	service := app.NewInventoryAccessCheckingService(f.service, checker)

	err := service.ConfirmPurchase(t.Context(), outsider, listID, uuid.New(), uuid.New(), uuid.New(), 1)

	require.ErrorIs(t, err, domain.ErrListNotFound)
	require.Equal(t, uuid.Nil(), checker.userID)
}
