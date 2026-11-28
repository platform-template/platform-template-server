package public

import (
	"context"
	"errors"
	"testing"

	"uuid"

	publicapi "access/api/server/publicapi"
	"access/internal/access/app"
	"access/internal/access/domain"
	sessiongrpc "access/internal/access/infra/grpc/session"

	"github.com/stretchr/testify/require"
)

type stubService struct {
	actorID uuid.UUID
	access  app.ResourceAccess
	err     error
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

type stubSessions struct {
	userID uuid.UUID
	err    error
}

func (s stubSessions) Resolve(context.Context, string) (uuid.UUID, error) { return s.userID, s.err }

func TestGrantMemberUsesSessionActor(t *testing.T) {
	actorID := uuid.New()
	memberID := uuid.New()
	resourceID := uuid.New()
	svc := &stubService{}
	handler := NewHandler(svc, stubSessions{userID: actorID})
	ctx := context.WithValue(t.Context(), sessionTokenKey{}, "session-token")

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

func TestGrantMemberRejectsMissingOrInvalidSession(t *testing.T) {
	handler := NewHandler(&stubService{}, stubSessions{err: sessiongrpc.ErrInvalidSession})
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

	response, err = handler.GrantMember(context.WithValue(t.Context(), sessionTokenKey{}, "token"), request)
	require.NoError(t, err)
	require.IsType(t, publicapi.GrantMember401Response{}, response)
}

func TestGrantMemberMapsAccessErrors(t *testing.T) {
	handler := NewHandler(
		&stubService{err: domain.ErrAccessDenied},
		stubSessions{userID: uuid.New()},
	)
	request := publicapi.GrantMemberRequestObject{
		ResourceType: string(domain.InventoryResource),
		ResourceId:   publicapi.ResourceId(uuid.New()),
		Body: &publicapi.GrantMemberJSONRequestBody{
			UserId: publicapi.UserId(uuid.New()),
			Role:   publicapi.MemberRoleRequestRoleViewer,
		},
	}

	response, err := handler.GrantMember(context.WithValue(t.Context(), sessionTokenKey{}, "token"), request)
	require.NoError(t, err)
	require.IsType(t, publicapi.GrantMember403Response{}, response)

	handler = NewHandler(&stubService{err: errors.New("storage unavailable")}, stubSessions{userID: uuid.New()})
	response, err = handler.GrantMember(context.WithValue(t.Context(), sessionTokenKey{}, "token"), request)
	require.NoError(t, err)
	require.IsType(t, publicapi.GrantMember500Response{}, response)
}
