package app

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"

	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/mysql"
)

type failingUnit struct {
	uow.UnitOfWorkWithRepositoryProvider[*mysql.RepositoryProvider]
	err error
}

type ownerRegistrar struct {
	inventoryID uuid.UUID
	ownerID     uuid.UUID
	err         error
}

type inventoryAccessChecker struct {
	allowed     bool
	err         error
	userID      uuid.UUID
	inventoryID uuid.UUID
}

func (c *inventoryAccessChecker) CanEditInventory(_ context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	c.userID, c.inventoryID = userID, inventoryID
	return c.allowed, c.err
}

func (c *inventoryAccessChecker) CanViewInventory(ctx context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	return c.CanEditInventory(ctx, userID, inventoryID)
}

func (c *inventoryAccessChecker) ListInventories(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return nil, c.err
}

func (r *ownerRegistrar) RegisterOwner(_ context.Context, inventoryID, ownerID uuid.UUID) error {
	r.inventoryID = inventoryID
	r.ownerID = ownerID
	return r.err
}

func (u failingUnit) ExecuteWithRepositoryProvider(_ context.Context, _ func(*mysql.RepositoryProvider) error) error {
	return u.err
}

func TestInventoryUnitErrors(t *testing.T) {
	expected := errors.New("transaction failed")
	svc := NewService(failingUnit{err: expected}, nil)
	_, err := svc.CreateProduct(t.Context(), "milk", domain.UnitMillilitres)
	require.ErrorIs(t, err, expected)
	_, err = svc.CreateProduct(t.Context(), " ", domain.UnitMillilitres)
	require.ErrorIs(t, err, domain.ErrInvalidProduct)
	_, err = svc.ListProducts(t.Context(), domain.ProductFilter{})
	require.ErrorIs(t, err, expected)
	_, err = svc.ListProducts(t.Context(), domain.ProductFilter{Limit: 101})
	require.ErrorIs(t, err, domain.ErrInvalidProductFilter)
	_, err = svc.GetProduct(t.Context(), uuid.New())
	require.ErrorIs(t, err, expected)
	_, err = svc.GetStock(t.Context(), uuid.New(), uuid.New())
	require.ErrorIs(t, err, expected)
	require.ErrorIs(t, svc.AddStock(t.Context(), uuid.New(), uuid.New(), 1), expected)
	require.ErrorIs(t, svc.Consume(t.Context(), uuid.New(), uuid.New()), expected)
}

func TestCreateOwnedInventoryRegistersAccessOwnerBeforePersistence(t *testing.T) {
	persistenceErr := errors.New("persistence failed")
	registrar := &ownerRegistrar{}
	ownerID := uuid.New()
	service := NewAccessRegisteringService(NewService(failingUnit{err: persistenceErr}, nil), registrar)

	_, err := service.CreateOwnedInventory(t.Context(), ownerID, "Kitchen")

	require.ErrorIs(t, err, persistenceErr)
	require.NotEqual(t, uuid.Nil(), registrar.inventoryID)
	require.Equal(t, ownerID, registrar.ownerID)
}

func TestCreateOwnedInventoryStopsWhenAccessRegistrationFails(t *testing.T) {
	registrationErr := errors.New("access unavailable")
	registrar := &ownerRegistrar{err: registrationErr}
	service := NewAccessRegisteringService(NewService(failingUnit{}, nil), registrar)

	_, err := service.CreateOwnedInventory(t.Context(), uuid.New(), "Kitchen")

	require.ErrorIs(t, err, registrationErr)
}

func TestAllocateMealRejectsInventoryWithoutEditorAccessBeforeUnitOfWork(t *testing.T) {
	checker := &inventoryAccessChecker{}
	service := NewAccessCheckingService(NewService(nil, nil), checker)
	actorID, inventoryID := uuid.New(), uuid.New()

	err := service.AllocateMeal(t.Context(), MealAllocation{
		PlanID: uuid.New(), ItemID: uuid.New(), Revision: uuid.New(), ActorID: actorID,
		ShoppingListID: uuid.New(), InventoryIDs: []uuid.UUID{inventoryID},
	})

	require.ErrorIs(t, err, domain.ErrInventoryNotFound)
	require.Equal(t, actorID, checker.userID)
	require.Equal(t, inventoryID, checker.inventoryID)
}
