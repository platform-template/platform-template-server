package public

import (
	"context"
	"errors"
	"testing"
	"time"

	"uuid"

	publicapi "access/api/server/publicapi"
	"access/internal/access/app"
	"access/internal/access/domain"

	"github.com/stretchr/testify/require"
)

type stubService struct {
	actorID uuid.UUID
	access  app.ResourceAccess
	err     error
	grants  []*domain.Grant
}

func (s *stubService) Echo(context.Context, string) (uuid.UUID, error) { return uuid.New(), nil }

func (s *stubService) Grant(_ context.Context, actorID uuid.UUID, access app.ResourceAccess) error {
	s.actorID = actorID
	s.access = access
	return s.err
}

func (s *stubService) Revoke(context.Context, uuid.UUID, domain.Resource, uuid.UUID) error {
	return s.err
}

func (s *stubService) ListResources(context.Context, uuid.UUID, domain.ResourceType) ([]*domain.Grant, error) {
	return s.grants, s.err
}

func (s *stubService) ListMembers(context.Context, uuid.UUID, domain.Resource) ([]*domain.Grant, error) {
	return s.grants, s.err
}

func TestGrantMemberUsesGatewayActor(t *testing.T) {
	actorID := uuid.New()
	memberID := uuid.New()
	resourceID := uuid.New()
	svc := &stubService{}
	handler := NewHandler(svc)
	ctx := context.WithValue(t.Context(), userIDKey{}, actorID)

	response, err := handler.GrantMember(ctx, publicapi.GrantMemberRequestObject{
		ResourceType: string(domain.InventoryResource),
		ResourceId:   publicapi.ResourceId(resourceID),
		Body: &publicapi.GrantMemberJSONRequestBody{
			UserId: publicapi.UserId(memberID),
			Role:   publicapi.MemberRoleRequestRoleEditor,
		},
	})

	require.NoError(t, err)
	require.IsType(t, publicapi.GrantMember204Response{}, response)
	require.Equal(t, actorID, svc.actorID)
	require.Equal(t, memberID, svc.access.UserID)
	require.Equal(t, domain.Editor, svc.access.Role)
	require.Equal(t, resourceID, svc.access.Resource.ID)
}

func TestGrantMemberRejectsMissingOrInvalidActor(t *testing.T) {
	handler := NewHandler(&stubService{})
	request := publicapi.GrantMemberRequestObject{
		ResourceType: string(domain.InventoryResource),
		ResourceId:   publicapi.ResourceId(uuid.New()),
		Body: &publicapi.GrantMemberJSONRequestBody{
			UserId: publicapi.UserId(uuid.New()),
			Role:   publicapi.MemberRoleRequestRoleViewer,
		},
	}

	response, err := handler.GrantMember(t.Context(), request)
	require.NoError(t, err)
	require.IsType(t, publicapi.GrantMember401Response{}, response)

	response, err = handler.GrantMember(context.WithValue(t.Context(), userIDKey{}, uuid.Nil()), request)
	require.NoError(t, err)
	require.IsType(t, publicapi.GrantMember401Response{}, response)
}

func TestGrantMemberMapsAccessErrors(t *testing.T) {
	handler := NewHandler(
		&stubService{err: domain.ErrAccessDenied},
	)
	request := publicapi.GrantMemberRequestObject{
		ResourceType: string(domain.InventoryResource),
		ResourceId:   publicapi.ResourceId(uuid.New()),
		Body: &publicapi.GrantMemberJSONRequestBody{
			UserId: publicapi.UserId(uuid.New()),
			Role:   publicapi.MemberRoleRequestRoleViewer,
		},
	}

	response, err := handler.GrantMember(context.WithValue(t.Context(), userIDKey{}, uuid.New()), request)
	require.NoError(t, err)
	require.IsType(t, publicapi.GrantMember403Response{}, response)

	handler = NewHandler(&stubService{err: errors.New("storage unavailable")})
	response, err = handler.GrantMember(context.WithValue(t.Context(), userIDKey{}, uuid.New()), request)
	require.NoError(t, err)
	require.IsType(t, publicapi.GrantMember500Response{}, response)
}

func TestListResourcesReturnsCurrentUserGrants(t *testing.T) {
	actorID, resourceID := uuid.New(), uuid.New()
	resource, err := domain.NewResource(domain.InventoryResource, resourceID)
	require.NoError(t, err)
	grant, err := domain.NewGrant(resource, actorID, domain.Editor, uuid.New(), time.Now())
	require.NoError(t, err)
	handler := NewHandler(&stubService{grants: []*domain.Grant{grant}})

	response, err := handler.ListResources(
		context.WithValue(t.Context(), userIDKey{}, actorID),
		publicapi.ListResourcesRequestObject{ResourceType: string(domain.InventoryResource)},
	)

	require.NoError(t, err)
	result, ok := response.(publicapi.ListResources200JSONResponse)
	require.True(t, ok)
	require.Len(t, result.Resources, 1)
	require.Equal(t, publicapi.ResourceId(resourceID), result.Resources[0].ResourceId)
	require.Equal(t, publicapi.ResourceRoleEditor, result.Resources[0].Role)
}

func TestListMembersMapsDeniedAccess(t *testing.T) {
	handler := NewHandler(
		&stubService{err: domain.ErrAccessDenied},
	)

	response, err := handler.ListMembers(
		context.WithValue(t.Context(), userIDKey{}, uuid.New()),
		publicapi.ListMembersRequestObject{
			ResourceType: string(domain.InventoryResource),
			ResourceId:   publicapi.ResourceId(uuid.New()),
		},
	)

	require.NoError(t, err)
	require.IsType(t, publicapi.ListMembers403Response{}, response)
}
