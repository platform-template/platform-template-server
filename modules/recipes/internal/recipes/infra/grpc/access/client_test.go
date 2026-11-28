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
}

func (f *fakeAPI) RegisterOwner(
	_ context.Context,
	request *accessapi.RegisterOwnerRequest,
	_ ...grpc.CallOption,
) (*accessapi.RegisterOwnerResponse, error) {
	f.request = request
	return &accessapi.RegisterOwnerResponse{}, nil
}

func (f *fakeAPI) Check(
	_ context.Context,
	request *accessapi.CheckRequest,
	_ ...grpc.CallOption,
) (*accessapi.CheckResponse, error) {
	f.checkRequest = request
	return &accessapi.CheckResponse{Allowed: true}, nil
}

func TestRegisterOwnerUsesRecipeResourceType(t *testing.T) {
	api := &fakeAPI{}
	ownerID, recipeID := uuid.New(), uuid.New()

	err := NewClient(api).RegisterOwner(t.Context(), recipeID, ownerID)

	require.NoError(t, err)
	require.Equal(t, "recipe", api.request.GetResourceType())
	require.Equal(t, recipeID.String(), api.request.GetResourceId())
	require.Equal(t, ownerID.String(), api.request.GetOwnerId())
}

func TestCanViewRecipeRequestsViewerAccess(t *testing.T) {
	api := &fakeAPI{}
	userID, recipeID := uuid.New(), uuid.New()

	allowed, err := NewClient(api).CanViewRecipe(t.Context(), userID, recipeID)

	require.NoError(t, err)
	require.True(t, allowed)
	require.Equal(t, "recipe", api.checkRequest.GetResourceType())
	require.Equal(t, recipeID.String(), api.checkRequest.GetResourceId())
	require.Equal(t, userID.String(), api.checkRequest.GetUserId())
	require.Equal(t, "viewer", api.checkRequest.GetRequiredRole())
}
