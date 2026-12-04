package mysql_tests

import (
	"context"
	"errors"
	"inventory/internal/inventory/app"
	"sync"
	"testing"
	"uuid"

	"inventory/internal/inventory/domain"
	inventorymysql "inventory/internal/inventory/infra/mysql"

	"github.com/stretchr/testify/require"
)

func TestPartialAllocationAndRollback(t *testing.T) {
	service, unit := newOutboxService(t)
	ctx := t.Context()
	first, err := service.CreateOwnedInventory(ctx, uuid.New(), "First allocation inventory")
	require.NoError(t, err)
	second, err := service.CreateOwnedInventory(ctx, uuid.New(), "Second allocation inventory")
	require.NoError(t, err)
	product, err := service.CreateProduct(ctx, "Allocation test product", domain.Unit("g"))
	require.NoError(t, err)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), first.ID(), product.ID(), 3))
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), second.ID(), product.ID(), 2))
	operation := uuid.New()
	inventories := []uuid.UUID{first.ID(), second.ID()}
	required := []domain.ReservationItem{{ProductID: product.ID(), Quantity: 8}}
	var result domain.AllocationResult
	var created bool
	execute := func(id uuid.UUID, items []domain.ReservationItem) error {
		callCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		return unit.ExecuteWithRepositoryProvider(callCtx, func(p *inventorymysql.RepositoryProvider) error {
			var err error
			result, created, err = p.Allocation(callCtx).Allocate(id, inventories, items)
			return err
		})
	}
	require.NoError(t, execute(operation, required))
	require.True(t, created)
	require.Len(t, result.Lines, 2)
	require.Equal(t, []domain.ReservationItem{{ProductID: product.ID(), Quantity: 3}}, result.Shortages)
	for _, line := range result.Lines {
		require.NotEqual(t, uuid.Nil(), line.ReservationID)
	}
	original := result
	require.NoError(t, execute(operation, required))
	require.False(t, created)
	require.Equal(t, original, result)
	require.ErrorIs(
		t,
		execute(operation, []domain.ReservationItem{{ProductID: product.ID(), Quantity: 7}}),
		domain.ErrAllocationConflict,
	)
	stockA, err := service.GetStock(app.WithTrustedInternal(ctx), first.ID(), product.ID())
	require.NoError(t, err)
	require.EqualValues(t, 3, stockA.ReservedQuantity)
	stockB, err := service.GetStock(app.WithTrustedInternal(ctx), second.ID(), product.ID())
	require.NoError(t, err)
	require.EqualValues(t, 2, stockB.ReservedQuantity)
	failure := errors.New("rollback")
	rollbackID := uuid.New()
	callCtx, done := context.WithCancel(ctx)
	err = unit.ExecuteWithRepositoryProvider(callCtx, func(p *inventorymysql.RepositoryProvider) error {
		_, _, err := p.Allocation(callCtx).Allocate(rollbackID, inventories, required)
		if err != nil {
			return err
		}
		return failure
	})
	done()
	require.ErrorIs(t, err, failure)
	require.NoError(t, execute(rollbackID, required))
	require.True(t, created)
	require.Empty(t, result.Lines)
	require.Equal(t, required, result.Shortages)
}

func TestConcurrentAllocationDoesNotOverreserve(t *testing.T) {
	service, unit := newOutboxService(t)
	ctx := t.Context()
	first, err := service.CreateOwnedInventory(ctx, uuid.New(), "Allocation fixture")
	require.NoError(t, err)
	concurrentProduct, err := service.CreateProduct(ctx, "Concurrent allocation product", domain.Unit("g"))
	require.NoError(t, err)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), first.ID(), concurrentProduct.ID(), 5))
	start := make(chan struct{})
	outcomes := make(chan domain.AllocationResult, 2)
	failures := make(chan error, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			callCtx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var allocation domain.AllocationResult
			err := unit.ExecuteWithRepositoryProvider(callCtx, func(p *inventorymysql.RepositoryProvider) error {
				var err error
				allocation, _, err = p.Allocation(callCtx).
					Allocate(uuid.New(), []uuid.UUID{first.ID()}, []domain.ReservationItem{{ProductID: concurrentProduct.ID(), Quantity: 4}})
				return err
			})
			if err != nil {
				failures <- err
				return
			}
			outcomes <- allocation
		}()
	}
	close(start)
	workers.Wait()
	close(failures)
	close(outcomes)
	for err := range failures {
		require.NoError(t, err)
	}
	totalReserved, totalShortage := int64(0), int64(0)
	for allocation := range outcomes {
		for _, line := range allocation.Lines {
			totalReserved += line.Quantity
		}
		for _, shortage := range allocation.Shortages {
			totalShortage += shortage.Quantity
		}
	}
	require.EqualValues(t, 5, totalReserved)
	require.EqualValues(t, 3, totalShortage)
}

func TestAllocationCancellationAndRollback(t *testing.T) {
	service, unit := newOutboxService(t)
	ctx := t.Context()
	first, err := service.CreateOwnedInventory(ctx, uuid.New(), "First allocation inventory")
	require.NoError(t, err)
	second, err := service.CreateOwnedInventory(ctx, uuid.New(), "Second allocation inventory")
	require.NoError(t, err)
	product, err := service.CreateProduct(ctx, "Allocation test product", domain.Unit("g"))
	require.NoError(t, err)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), first.ID(), product.ID(), 3))
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), second.ID(), product.ID(), 2))
	operation := uuid.New()
	inventories := []uuid.UUID{first.ID(), second.ID()}
	required := []domain.ReservationItem{{ProductID: product.ID(), Quantity: 8}}
	var result domain.AllocationResult
	var created bool
	execute := func(id uuid.UUID, items []domain.ReservationItem) error {
		callCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		return unit.ExecuteWithRepositoryProvider(callCtx, func(p *inventorymysql.RepositoryProvider) error {
			var err error
			result, created, err = p.Allocation(callCtx).Allocate(id, inventories, items)
			return err
		})
	}
	require.NoError(t, execute(operation, required))
	require.True(t, created)
	require.Len(t, result.Lines, 2)
	failure := errors.New("rollback")
	cancel := func(id uuid.UUID) (bool, error) {
		operationCtx, done := context.WithCancel(ctx)
		defer done()
		var changed bool
		err := unit.ExecuteWithRepositoryProvider(operationCtx, func(p *inventorymysql.RepositoryProvider) error {
			var err error
			changed, err = p.Allocation(operationCtx).Cancel(id)
			return err
		})
		return changed, err
	}
	cancelCtx, stopCancel := context.WithCancel(ctx)
	err = unit.ExecuteWithRepositoryProvider(cancelCtx, func(p *inventorymysql.RepositoryProvider) error {
		_, err := p.Allocation(cancelCtx).Cancel(operation)
		if err != nil {
			return err
		}
		return failure
	})
	stopCancel()
	require.ErrorIs(t, err, failure)
	stockA, err := service.GetStock(app.WithTrustedInternal(ctx), first.ID(), product.ID())
	require.NoError(t, err)
	require.EqualValues(t, 3, stockA.ReservedQuantity)
	changed, err := cancel(operation)
	require.NoError(t, err)
	require.True(t, changed)
	changed, err = cancel(operation)
	require.NoError(t, err)
	require.False(t, changed)
	stockA, err = service.GetStock(app.WithTrustedInternal(ctx), first.ID(), product.ID())
	require.NoError(t, err)
	require.Zero(t, stockA.ReservedQuantity)
	stockB, err := service.GetStock(app.WithTrustedInternal(ctx), second.ID(), product.ID())
	require.NoError(t, err)
	require.Zero(t, stockB.ReservedQuantity)
	require.ErrorIs(t, execute(operation, required), domain.ErrAllocationCancelled)
	early := uuid.New()
	changed, err = cancel(early)
	require.NoError(t, err)
	require.True(t, changed)
	require.ErrorIs(t, execute(early, required), domain.ErrAllocationCancelled)
	changed, err = cancel(early)
	require.NoError(t, err)
	require.False(t, changed)
}

func TestConcurrentCancellationAndAllocation(t *testing.T) {
	service, unit := newOutboxService(t)
	ctx := t.Context()
	first, err := service.CreateOwnedInventory(ctx, uuid.New(), "Allocation fixture")
	require.NoError(t, err)
	raceProduct, err := service.CreateProduct(ctx, "Cancellation race product", domain.Unit("g"))
	require.NoError(t, err)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), first.ID(), raceProduct.ID(), 5))
	raceID := uuid.New()
	gate := make(chan struct{})
	raceErrors := make(chan error, 2)
	var raceWorkers sync.WaitGroup
	for _, isCancel := range []bool{false, true} {
		raceWorkers.Add(1)
		go func(cancelOperation bool) {
			defer raceWorkers.Done()
			<-gate
			raceCtx, done := context.WithCancel(context.Background())
			defer done()
			err := unit.ExecuteWithRepositoryProvider(raceCtx, func(p *inventorymysql.RepositoryProvider) error {
				if cancelOperation {
					_, err := p.Allocation(raceCtx).Cancel(raceID)
					return err
				}
				_, _, err := p.Allocation(raceCtx).
					Allocate(raceID, []uuid.UUID{first.ID()}, []domain.ReservationItem{{ProductID: raceProduct.ID(), Quantity: 4}})
				if errors.Is(err, domain.ErrAllocationCancelled) {
					return nil
				}
				return err
			})
			raceErrors <- err
		}(isCancel)
	}
	close(gate)
	raceWorkers.Wait()
	close(raceErrors)
	for err := range raceErrors {
		require.NoError(t, err)
	}
	raceStock, err := service.GetStock(app.WithTrustedInternal(ctx), first.ID(), raceProduct.ID())
	require.NoError(t, err)
	require.Zero(t, raceStock.ReservedQuantity)
}

func TestCancellationCannotReleasePartlyConsumedAllocation(t *testing.T) {
	service, unit := newOutboxService(t)
	ctx := t.Context()
	first, err := service.CreateOwnedInventory(ctx, uuid.New(), "First allocation inventory")
	require.NoError(t, err)
	second, err := service.CreateOwnedInventory(ctx, uuid.New(), "Second allocation inventory")
	require.NoError(t, err)
	inventories := []uuid.UUID{first.ID(), second.ID()}
	var result domain.AllocationResult

	execute := func(id uuid.UUID, items []domain.ReservationItem) error {
		callCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		return unit.ExecuteWithRepositoryProvider(callCtx, func(p *inventorymysql.RepositoryProvider) error {
			var err error
			result, _, err = p.Allocation(callCtx).Allocate(id, inventories, items)
			return err
		})
	}
	cancel := func(id uuid.UUID) (bool, error) {
		operationCtx, done := context.WithCancel(ctx)
		defer done()
		var changed bool
		err := unit.ExecuteWithRepositoryProvider(operationCtx, func(p *inventorymysql.RepositoryProvider) error {
			var err error
			changed, err = p.Allocation(operationCtx).Cancel(id)
			return err
		})
		return changed, err
	}
	consumedProduct, err := service.CreateProduct(ctx, "Partly consumed allocation", domain.Unit("g"))
	require.NoError(t, err)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), first.ID(), consumedProduct.ID(), 2))
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), second.ID(), consumedProduct.ID(), 2))
	consumedID := uuid.New()
	require.NoError(t, execute(consumedID, []domain.ReservationItem{{ProductID: consumedProduct.ID(), Quantity: 4}}))
	require.Len(t, result.Lines, 2)
	consumedLine := result.Lines[1]
	otherLine := result.Lines[0]
	require.NoError(t, service.Consume(ctx, consumedLine.InventoryID, consumedLine.ReservationID))
	_, err = cancel(consumedID)
	require.ErrorIs(t, err, domain.ErrReservationConsumed)
	stillReserved, err := service.GetStock(app.WithTrustedInternal(ctx), otherLine.InventoryID, consumedProduct.ID())
	require.NoError(t, err)
	require.EqualValues(t, 2, stillReserved.ReservedQuantity)
}

func TestAllocationCompletionIsIdempotent(t *testing.T) {
	service, unit := newOutboxService(t)
	ctx := t.Context()
	first, err := service.CreateOwnedInventory(ctx, uuid.New(), "First allocation inventory")
	require.NoError(t, err)
	second, err := service.CreateOwnedInventory(ctx, uuid.New(), "Second allocation inventory")
	require.NoError(t, err)
	inventories := []uuid.UUID{first.ID(), second.ID()}
	var result domain.AllocationResult

	execute := func(id uuid.UUID, items []domain.ReservationItem) error {
		callCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		return unit.ExecuteWithRepositoryProvider(callCtx, func(p *inventorymysql.RepositoryProvider) error {
			var err error
			result, _, err = p.Allocation(callCtx).Allocate(id, inventories, items)
			return err
		})
	}
	cancel := func(id uuid.UUID) (bool, error) {
		operationCtx, done := context.WithCancel(ctx)
		defer done()
		var changed bool
		err := unit.ExecuteWithRepositoryProvider(operationCtx, func(p *inventorymysql.RepositoryProvider) error {
			var err error
			changed, err = p.Allocation(operationCtx).Cancel(id)
			return err
		})
		return changed, err
	}
	completedProduct, err := service.CreateProduct(ctx, "Completed meal allocation", domain.Unit("g"))
	require.NoError(t, err)
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), first.ID(), completedProduct.ID(), 2))
	require.NoError(t, service.AddStock(app.WithTrustedInternal(ctx), second.ID(), completedProduct.ID(), 2))
	completedID := uuid.New()
	require.NoError(t, execute(completedID, []domain.ReservationItem{{ProductID: completedProduct.ID(), Quantity: 4}}))
	require.Len(t, result.Lines, 2)
	consume := func(id uuid.UUID) (bool, error) {
		operationCtx, done := context.WithCancel(ctx)
		defer done()
		var changed bool
		err := unit.ExecuteWithRepositoryProvider(operationCtx, func(p *inventorymysql.RepositoryProvider) error {
			var err error
			changed, err = p.Allocation(operationCtx).Consume(id)
			return err
		})
		return changed, err
	}
	changed, err := consume(completedID)
	require.NoError(t, err)
	require.True(t, changed)
	changed, err = consume(completedID)
	require.NoError(t, err)
	require.False(t, changed)
	for _, inventoryID := range inventories {
		stock, err := service.GetStock(app.WithTrustedInternal(ctx), inventoryID, completedProduct.ID())
		require.NoError(t, err)
		require.Zero(t, stock.Quantity)
		require.Zero(t, stock.ReservedQuantity)
	}
	_, err = cancel(completedID)
	require.ErrorIs(t, err, domain.ErrReservationConsumed)
}
