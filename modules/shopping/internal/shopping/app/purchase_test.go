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
