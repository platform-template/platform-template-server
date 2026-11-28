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
	request      *accessapi.RegisterOwnerRequest
	checkRequest *accessapi.CheckRequest
	err          error
	allowed      bool
}

func (f *fakeAPI) Check(
	_ context.Context,
	request *accessapi.CheckRequest,
	_ ...grpc.CallOption,
) (*accessapi.CheckResponse, error) {
	f.checkRequest = request
	return &accessapi.CheckResponse{Allowed: f.allowed}, f.err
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

func TestCanEditInventoryRequiresEditor(t *testing.T) {
	api := &fakeAPI{allowed: true}
	userID, inventoryID := uuid.New(), uuid.New()

	allowed, err := NewClient(api).CanEditInventory(t.Context(), userID, inventoryID)

	require.NoError(t, err)
	require.True(t, allowed)
	require.Equal(t, "inventory", api.checkRequest.GetResourceType())
	require.Equal(t, inventoryID.String(), api.checkRequest.GetResourceId())
	require.Equal(t, userID.String(), api.checkRequest.GetUserId())
	require.Equal(t, "editor", api.checkRequest.GetRequiredRole())
}
