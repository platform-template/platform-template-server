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

	checkRequest *accessapi.CheckRequest
}

func (f *fakeAPI) Check(
	_ context.Context,
	request *accessapi.CheckRequest,
	_ ...grpc.CallOption,
) (*accessapi.CheckResponse, error) {
	f.checkRequest = request
	return &accessapi.CheckResponse{Allowed: true}, nil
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
