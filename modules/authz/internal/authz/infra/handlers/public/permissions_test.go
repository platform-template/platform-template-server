package public

import (
	"context"
	"testing"
	"time"
	"uuid"

	publicapi "authz/api/server/publicapi"
	"authz/internal/authz/app"
	"authz/internal/authz/domain"

	openapitypes "github.com/oapi-codegen/runtime/types"
	"github.com/stretchr/testify/require"
)

type permissionService struct {
	actor  uuid.UUID
	target uuid.UUID
	result domain.Permissions
	err    error
}

func (s *permissionService) GrantAccess(
	context.Context,
	uuid.UUID,
	uuid.UUID,
	string,
) error {
	return nil
}

func (s *permissionService) RevokeAccess(
	context.Context,
	uuid.UUID,
	uuid.UUID,
	string,
) error {
	return nil
}

func (s *permissionService) ListOwnPermissions(
	_ context.Context,
	actor uuid.UUID,
) (domain.Permissions, error) {
	s.actor = actor
	return s.result, s.err
}

func (s *permissionService) ListUserPermissions(
	_ context.Context,
	actor, target uuid.UUID,
) (domain.Permissions, error) {
	s.actor, s.target = actor, target
	return s.result, s.err
}

type permissionSessions struct{ userID uuid.UUID }

func (s permissionSessions) Resolve(
	context.Context,
	string,
) (uuid.UUID, error) {
	return s.userID, nil
}

func TestOwnPermissionsUsesSessionActor(t *testing.T) {
	user := uuid.New()
	expires := time.Now().UTC().Add(time.Hour)
	sourceID := uuid.New()
	svc := &permissionService{
		result: domain.Permissions{Grants: []domain.EffectiveGrant{
			{
				ModuleKey: "inventory",
				Sources: []domain.GrantSource{{
					Kind:      domain.GrantSourceSubscription,
					GrantedAt: time.Now(),
					SourceID:  &sourceID,
					ExpiresAt: &expires,
				}},
			},
		}},
	}
	handler := NewHandler(svc, permissionSessions{userID: user})
	ctx := context.WithValue(t.Context(), sessionTokenKey{}, "token")

	response, err := handler.ListOwnPermissions(
		ctx,
		publicapi.ListOwnPermissionsRequestObject{},
	)

	require.NoError(t, err)
	require.Equal(t, user, svc.actor)
	result, ok := response.(publicapi.ListOwnPermissions200JSONResponse)
	require.True(t, ok)
	require.Len(t, result.Grants, 1)
	require.Len(t, result.Grants[0].Sources, 1)
	source := result.Grants[0].Sources[0]
	require.Equal(t, publicapi.Subscription, source.Kind)
	require.Equal(t, (*openapitypes.UUID)(&sourceID), source.SourceId)
	require.Equal(t, &expires, source.ExpiresAt)
}

func TestTargetPermissionsMapsPermissionDenied(t *testing.T) {
	actor, target := uuid.New(), uuid.New()
	svc := &permissionService{err: app.ErrPermissionDenied}
	handler := NewHandler(svc, permissionSessions{userID: actor})
	ctx := context.WithValue(t.Context(), sessionTokenKey{}, "token")

	response, err := handler.ListUserPermissions(
		ctx,
		publicapi.ListUserPermissionsRequestObject{
			UserId: openapitypes.UUID(target),
		},
	)

	require.NoError(t, err)
	require.IsType(t, publicapi.ListUserPermissions403Response{}, response)
	require.Equal(t, actor, svc.actor)
	require.Equal(t, target, svc.target)
}

func TestPermissionsRequiresSession(t *testing.T) {
	handler := NewHandler(
		&permissionService{},
		permissionSessions{userID: uuid.New()},
	)

	response, err := handler.ListOwnPermissions(
		t.Context(),
		publicapi.ListOwnPermissionsRequestObject{},
	)

	require.NoError(t, err)
	require.IsType(t, publicapi.ListOwnPermissions401Response{}, response)
}

func TestEmptyPermissionResponseContainsArray(t *testing.T) {
	result := permissionsResponse(domain.Permissions{Superuser: true})
	require.True(t, result.Superuser)
	require.NotNil(t, result.Grants)
	require.Empty(t, result.Grants)
}
