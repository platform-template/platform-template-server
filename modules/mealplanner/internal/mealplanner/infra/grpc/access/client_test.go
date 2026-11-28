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
	allowed      bool
}

func (f *fakeAPI) Check(
	_ context.Context,
	request *accessapi.CheckRequest,
	_ ...grpc.CallOption,
) (*accessapi.CheckResponse, error) {
	f.checkRequest = request
	return &accessapi.CheckResponse{Allowed: f.allowed}, nil
}

func (f *fakeAPI) RegisterOwner(
	_ context.Context,
	request *accessapi.RegisterOwnerRequest,
	_ ...grpc.CallOption,
) (*accessapi.RegisterOwnerResponse, error) {
	f.request = request
	return &accessapi.RegisterOwnerResponse{}, nil
}

func TestRegisterOwnerUsesMealPlanResourceType(t *testing.T) {
	api := &fakeAPI{}
	ownerID, planID := uuid.New(), uuid.New()

	err := NewClient(api).RegisterOwner(t.Context(), planID, ownerID)

	require.NoError(t, err)
	require.Equal(t, "meal_plan", api.request.GetResourceType())
	require.Equal(t, planID.String(), api.request.GetResourceId())
	require.Equal(t, ownerID.String(), api.request.GetOwnerId())
}

func TestCheckResourcesRequiresEditor(t *testing.T) {
	api := &fakeAPI{allowed: true}
	userID, inventoryID := uuid.New(), uuid.New()

	err := NewClient(api).CheckResources(t.Context(), userID, "inventory", []uuid.UUID{inventoryID}, "editor")

	require.NoError(t, err)
	require.Equal(t, "inventory", api.checkRequest.GetResourceType())
	require.Equal(t, inventoryID.String(), api.checkRequest.GetResourceId())
	require.Equal(t, userID.String(), api.checkRequest.GetUserId())
	require.Equal(t, "editor", api.checkRequest.GetRequiredRole())
}
