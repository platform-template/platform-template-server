package integration_tests

import (
	"testing"
	"time"
	"uuid"

	"authz/internal/authz/app"
	"authz/internal/authz/domain"
	authzmysql "authz/internal/authz/infra/mysql"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"
)

func TestEffectivePermissionsKeepIndependentSources(t *testing.T) {
	clearTables(t)
	ctx := t.Context()
	svc := app.NewService(
		uow.NewUnitOfWork(
			mysql.NewConnectionPool(testClient),
			authzmysql.NewRepositoryProvider,
		),
	)
	admin, user := uuid.New(), uuid.New()
	first, second, expired, revoked := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	expiresAt := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
	require.NoError(t, svc.BootstrapSuperuser(ctx, admin))
	require.NoError(t, svc.GrantAccess(ctx, admin, user, "inventory"))
	for _, source := range []uuid.UUID{first, second, revoked} {
		require.NoError(
			t,
			svc.GrantEntitlement(
				ctx,
				user,
				source,
				[]string{"inventory"},
				expiresAt,
			),
		)
	}
	require.NoError(
		t,
		svc.GrantEntitlement(
			ctx,
			user,
			expired,
			[]string{"recipes"},
			time.Now().Add(-time.Minute),
		),
	)
	require.NoError(t, svc.RevokeEntitlement(ctx, user, revoked))

	permissions, err := svc.ListOwnPermissions(ctx, user)

	require.NoError(t, err)
	require.False(t, permissions.Superuser)
	require.Len(t, permissions.Grants, 1)
	grant := permissions.Grants[0]
	require.Equal(t, domain.ModuleKey("inventory"), grant.ModuleKey)
	require.Len(t, grant.Sources, 3)
	require.Equal(t, domain.GrantSourceManual, grant.Sources[0].Kind)
	require.Equal(t, &admin, grant.Sources[0].GrantedBy)
	require.Nil(t, grant.Sources[0].ExpiresAt)
	ids := make([]uuid.UUID, 0, 2)
	for _, source := range grant.Sources[1:] {
		require.Equal(t, domain.GrantSourceSubscription, source.Kind)
		require.NotNil(t, source.SourceID)
		ids = append(ids, *source.SourceID)
		require.Equal(t, &expiresAt, source.ExpiresAt)
	}
	require.ElementsMatch(t, []uuid.UUID{first, second}, ids)
}

func TestTargetPermissionLookupRequiresSuperuser(t *testing.T) {
	clearTables(t)
	ctx := t.Context()
	svc := app.NewService(
		uow.NewUnitOfWork(
			mysql.NewConnectionPool(testClient),
			authzmysql.NewRepositoryProvider,
		),
	)
	admin, user := uuid.New(), uuid.New()
	require.NoError(t, svc.BootstrapSuperuser(ctx, admin))

	_, err := svc.ListUserPermissions(ctx, user, user)
	require.ErrorIs(t, err, app.ErrPermissionDenied)
	_, err = svc.ListUserPermissions(ctx, user, admin)
	require.ErrorIs(t, err, app.ErrPermissionDenied)
	permissions, err := svc.ListUserPermissions(ctx, admin, user)
	require.NoError(t, err)
	require.False(t, permissions.Superuser)
	require.Empty(t, permissions.Grants)
	permissions, err = svc.ListOwnPermissions(ctx, admin)
	require.NoError(t, err)
	require.True(t, permissions.Superuser)
	require.Empty(t, permissions.Grants)
}

func TestEffectivePermissionsAfterManualRevoke(t *testing.T) {
	clearTables(t)
	ctx := t.Context()
	svc := app.NewService(
		uow.NewUnitOfWork(
			mysql.NewConnectionPool(testClient),
			authzmysql.NewRepositoryProvider,
		),
	)
	admin, user := uuid.New(), uuid.New()
	require.NoError(t, svc.BootstrapSuperuser(ctx, admin))
	require.NoError(t, svc.GrantAccess(ctx, admin, user, "inventory"))
	require.NoError(
		t,
		svc.GrantEntitlement(
			ctx,
			user,
			uuid.New(),
			[]string{"inventory"},
			time.Now().Add(time.Hour),
		),
	)

	require.NoError(t, svc.RevokeAccess(ctx, admin, user, "inventory"))

	permissions, err := svc.ListOwnPermissions(ctx, user)
	require.NoError(t, err)
	require.Len(t, permissions.Grants, 1)
	require.Len(t, permissions.Grants[0].Sources, 1)
	require.Equal(
		t,
		domain.GrantSourceSubscription,
		permissions.Grants[0].Sources[0].Kind,
	)
}
