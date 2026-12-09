//go:build e2e

package e2e

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"e2e/internal/helpers"
)

func TestPublicEffectivePermissionLookup(t *testing.T) {
	ctx := t.Context()
	admin := suite.Admin(ctx, t)
	user := suite.CreateUser(ctx, t, "PermissionReader")
	c := suite.HTTP(ctx, t)
	ownPath := helpers.GrantPath + "/me"
	targetPath := helpers.GrantPath + "/" + user.ID

	c.Expect(ctx, t, helpers.User{}, http.MethodGet, ownPath, nil, http.StatusUnauthorized)
	c.Expect(ctx, t, user, http.MethodGet, targetPath, nil, http.StatusForbidden)
	own := helpers.GetJSON[helpers.PermissionView](ctx, t, c, user, ownPath)
	require.False(t, own.Superuser)
	require.NotNil(t, own.Grants)
	require.Empty(t, own.Grants)

	c.Expect(
		ctx,
		t,
		admin,
		http.MethodPost,
		helpers.GrantPath,
		map[string]string{
			"target_user_id": user.ID,
			"module_key":     "inventory",
		},
		http.StatusNoContent,
	)

	own = helpers.GetJSON[helpers.PermissionView](ctx, t, c, user, ownPath)
	target := helpers.GetJSON[helpers.PermissionView](ctx, t, c, admin, targetPath)
	require.Equal(t, own, target)
	require.Len(t, own.Grants, 1)
	require.Equal(t, "inventory", own.Grants[0].ModuleKey)
	require.Len(t, own.Grants[0].Sources, 1)
	source := own.Grants[0].Sources[0]
	require.Equal(t, "manual", source.Kind)
	require.Equal(t, &admin.ID, source.GrantedBy)
	require.Nil(t, source.ExpiresAt)

	c.Expect(ctx, t, admin, http.MethodDelete, targetPath+"/inventory", nil, http.StatusNoContent)
	own = helpers.GetJSON[helpers.PermissionView](ctx, t, c, user, ownPath)
	require.Empty(t, own.Grants)
}
