package inventory

import (
	"context"
	"testing"
	"uuid"

	inventoryapi "inventory/api/server/internalapi"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type catalogStub struct {
	inventoryapi.InventoryServiceClient
	response *inventoryapi.Product
	err      error
}

func (c catalogStub) GetProduct(
	context.Context, *inventoryapi.GetProductRequest, ...grpc.CallOption,
) (*inventoryapi.Product, error) {
	return c.response, c.err
}

func TestProductExists(t *testing.T) {
	id := uuid.New()
	for _, tc := range []struct {
		name      string
		stub      catalogStub
		want      bool
		wantError bool
	}{
		{name: "exists", stub: catalogStub{response: &inventoryapi.Product{Id: id.String()}}, want: true},
		{name: "missing", stub: catalogStub{err: status.Error(codes.NotFound, "missing")}},
		{name: "unavailable", stub: catalogStub{err: status.Error(codes.Unavailable, "unavailable")}, wantError: true},
		{name: "empty response", wantError: true},
		{name: "wrong product", stub: catalogStub{response: &inventoryapi.Product{Id: uuid.New().String()}}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exists, err := NewClient(tc.stub).ProductExists(t.Context(), id)
			require.Equal(t, tc.want, exists)
			if tc.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
	// Invalid IDs are rejected without calling the catalog.
	exists, err := NewClient(nil).ProductExists(t.Context(), uuid.Nil())
	require.NoError(t, err)
	require.False(t, exists)
}
