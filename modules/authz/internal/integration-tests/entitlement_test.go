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

func TestIndependentEntitlementSources(t *testing.T) {
	const (
		inventory = "inventory"
		recipes   = "recipes"
		shopping  = "shopping"
	)
	ctx := t.Context()
	svc := app.NewService(
		uow.NewUnitOfWork(
			mysql.NewConnectionPool(testClient),
			authzmysql.NewRepositoryProvider,
		),
	)
	admin, user, first, second := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	clearTables(t)
	require.NoError(t, svc.BootstrapSuperuser(ctx, admin))
	require.NoError(t, svc.GrantAccess(ctx, admin, user, inventory))
	expiration := time.Now().
		Add(time.Hour).
		UTC().
		Truncate(time.Microsecond)
	require.NoError(
		t,
		svc.GrantEntitlement(
			ctx,
			user,
			first,
			[]string{inventory, shopping},
			expiration,
		),
	)
	require.NoError(
		t,
		svc.GrantEntitlement(
			ctx,
			user,
			first,
			[]string{shopping, inventory},
			expiration,
		),
	)
	require.ErrorIs(
		t,
		svc.GrantEntitlement(
			ctx,
			user,
			first,
			[]string{recipes},
			expiration,
		),
		domain.ErrEntitlementConflict,
	)
	require.NoError(
		t,
		svc.GrantEntitlement(
			ctx,
			user,
			second,
			[]string{shopping},
			expiration,
		),
	)
	grants, superuser, err := svc.ListAccess(ctx, user)
	require.NoError(t, err)
	require.False(t, superuser)
	require.Len(t, grants, 2)
	require.Equal(t, inventory, grants[0].ModuleKey.String())
	require.Equal(t, &admin, grants[0].GrantedBy)

	require.NoError(t, svc.RevokeEntitlement(ctx, user, first))
	require.NoError(t, svc.RevokeEntitlement(ctx, user, first))
	require.ErrorIs(
		t,
		svc.GrantEntitlement(
			ctx,
			user,
			first,
			[]string{inventory, shopping},
			expiration,
		),
		domain.ErrEntitlementConflict,
	)
	for _, module := range []string{inventory, shopping} {
		allowed, err := svc.CheckAccess(ctx, user, module)
		require.NoError(t, err)
		require.True(t, allowed)
	}
	require.NoError(t, svc.RevokeEntitlement(ctx, user, second))
	allowed, err := svc.CheckAccess(ctx, user, shopping)
	require.NoError(t, err)
	require.False(t, allowed)
	allowed, err = svc.CheckAccess(ctx, user, inventory)
	require.NoError(t, err)
	require.True(t, allowed)
	require.NoError(
		t,
		svc.GrantEntitlement(
			ctx,
			user,
			uuid.New(),
			[]string{recipes},
			time.Now().Add(-time.Minute),
		),
	)
	allowed, err = svc.CheckAccess(ctx, user, recipes)
	require.NoError(t, err)
	require.False(t, allowed)

	late := uuid.New()
	require.NoError(t, svc.RevokeEntitlement(ctx, user, late))
	require.ErrorIs(
		t,
		svc.GrantEntitlement(
			ctx,
			user,
			late,
			[]string{recipes},
			expiration,
		),
		domain.ErrEntitlementConflict,
	)
}
