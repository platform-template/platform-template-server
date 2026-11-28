package access

import (
	"context"
	"testing"
	"uuid"

	accessapi "access/api/server/internalapi"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type fakeAPI struct {
	accessapi.AccessServiceClient
	request *accessapi.RegisterOwnerRequest
	err     error
}

func (f *fakeAPI) RegisterOwner(
	_ context.Context,
	request *accessapi.RegisterOwnerRequest,
	_ ...grpc.CallOption,
) (*accessapi.RegisterOwnerResponse, error) {
	f.request = request
	return &accessapi.RegisterOwnerResponse{}, f.err
}

func TestRegisterOwnerUsesInventoryResourceType(t *testing.T) {
	api := &fakeAPI{}
	ownerID, inventoryID := uuid.New(), uuid.New()

	err := NewClient(api).RegisterOwner(t.Context(), inventoryID, ownerID)

	require.NoError(t, err)
	require.Equal(t, "inventory", api.request.GetResourceType())
	require.Equal(t, inventoryID.String(), api.request.GetResourceId())
	require.Equal(t, ownerID.String(), api.request.GetOwnerId())
}
