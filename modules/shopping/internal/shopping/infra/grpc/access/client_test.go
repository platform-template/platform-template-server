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
	request              *accessapi.CheckRequest
	registerOwnerRequest *accessapi.RegisterOwnerRequest
	response             *accessapi.CheckResponse
	listResponse         *accessapi.ListResourcesResponse
	err                  error
}

func (f *fakeAPI) ListResources(
	_ context.Context,
	_ *accessapi.ListResourcesRequest,
	_ ...grpc.CallOption,
) (*accessapi.ListResourcesResponse, error) {
	return f.listResponse, f.err
}

func (f *fakeAPI) RegisterOwner(
	_ context.Context,
	request *accessapi.RegisterOwnerRequest,
	_ ...grpc.CallOption,
) (*accessapi.RegisterOwnerResponse, error) {
	f.registerOwnerRequest = request
	return &accessapi.RegisterOwnerResponse{}, f.err
}

func (f *fakeAPI) Check(
	_ context.Context,
	request *accessapi.CheckRequest,
	_ ...grpc.CallOption,
) (*accessapi.CheckResponse, error) {
	f.request = request
	return f.response, f.err
}

func TestCanEditInventoryRequestsEditorAccess(t *testing.T) {
	api := &fakeAPI{response: &accessapi.CheckResponse{Allowed: true}}
	userID, inventoryID := uuid.New(), uuid.New()

	allowed, err := NewClient(api).CanEditInventory(t.Context(), userID, inventoryID)

	require.NoError(t, err)
	require.True(t, allowed)
	require.Equal(t, "inventory", api.request.GetResourceType())
	require.Equal(t, inventoryID.String(), api.request.GetResourceId())
	require.Equal(t, userID.String(), api.request.GetUserId())
	require.Equal(t, "editor", api.request.GetRequiredRole())
}

func TestRegisterOwnerUsesShoppingListResourceType(t *testing.T) {
	api := &fakeAPI{}
	ownerID, listID := uuid.New(), uuid.New()

	err := NewClient(api).RegisterOwner(t.Context(), listID, ownerID)

	require.NoError(t, err)
	require.Equal(t, "shopping_list", api.registerOwnerRequest.GetResourceType())
	require.Equal(t, listID.String(), api.registerOwnerRequest.GetResourceId())
	require.Equal(t, ownerID.String(), api.registerOwnerRequest.GetOwnerId())
}

func TestCanEditShoppingListRequestsEditorAccess(t *testing.T) {
	api := &fakeAPI{response: &accessapi.CheckResponse{Allowed: true}}
	userID, listID := uuid.New(), uuid.New()

	allowed, err := NewClient(api).CanEditShoppingList(t.Context(), userID, listID)

	require.NoError(t, err)
	require.True(t, allowed)
	require.Equal(t, "shopping_list", api.request.GetResourceType())
	require.Equal(t, listID.String(), api.request.GetResourceId())
	require.Equal(t, userID.String(), api.request.GetUserId())
	require.Equal(t, "editor", api.request.GetRequiredRole())
}

func TestListShoppingListsParsesAccessibleResourceIDs(t *testing.T) {
	listID := uuid.New()
	api := &fakeAPI{listResponse: &accessapi.ListResourcesResponse{
		Grants: []*accessapi.ResourceGrant{{ResourceId: listID.String()}},
	}}

	listIDs, err := NewClient(api).ListShoppingLists(t.Context(), uuid.New())

	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{listID}, listIDs)
}

func TestCanViewShoppingListRequestsViewerAccess(t *testing.T) {
	api := &fakeAPI{response: &accessapi.CheckResponse{Allowed: true}}
	userID, listID := uuid.New(), uuid.New()

	allowed, err := NewClient(api).CanViewShoppingList(t.Context(), userID, listID)

	require.NoError(t, err)
	require.True(t, allowed)
	require.Equal(t, "shopping_list", api.request.GetResourceType())
	require.Equal(t, "viewer", api.request.GetRequiredRole())
	require.Equal(t, userID.String(), api.request.GetUserId())
	require.Equal(t, listID.String(), api.request.GetResourceId())
}
