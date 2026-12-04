//go:build e2e

package e2e

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

type permissionView struct {
	Superuser bool
	Grants    []struct {
		ModuleKey string `json:"module_key"`
		Sources   []struct {
			Kind      string
			SourceID  *string `json:"source_id"`
			GrantedBy *string `json:"granted_by"`
			ExpiresAt *string `json:"expires_at"`
		}
	}
}

func TestPublicEffectivePermissionLookup(t *testing.T) {
	ctx := t.Context()
	admin := adminUser(ctx, t)
	user := createSystemUser(ctx, t, "PermissionReader")
	c := newSystemHTTP(ctx, t)
	ownPath := grantPath + "/me"
	targetPath := grantPath + "/" + user.id

	c.expect(ctx, t, systemUser{}, http.MethodGet, ownPath, nil, http.StatusUnauthorized)
	c.expect(ctx, t, user, http.MethodGet, targetPath, nil, http.StatusForbidden)
	own := decodeJSON[permissionView](t, c.expect(ctx, t, user, http.MethodGet, ownPath, nil, http.StatusOK))
	require.False(t, own.Superuser)
	require.NotNil(t, own.Grants)
	require.Empty(t, own.Grants)

	c.expect(ctx, t, admin, http.MethodPost, grantPath, map[string]string{
		"target_user_id": user.id,
		"module_key":     "inventory",
	}, http.StatusNoContent)

	own = decodeJSON[permissionView](t, c.expect(ctx, t, user, http.MethodGet, ownPath, nil, http.StatusOK))
	target := decodeJSON[permissionView](t, c.expect(ctx, t, admin, http.MethodGet, targetPath, nil, http.StatusOK))
	require.Equal(t, own, target)
	require.Len(t, own.Grants, 1)
	require.Equal(t, "inventory", own.Grants[0].ModuleKey)
	require.Len(t, own.Grants[0].Sources, 1)
	source := own.Grants[0].Sources[0]
	require.Equal(t, "manual", source.Kind)
	require.Equal(t, &admin.id, source.GrantedBy)
	require.Nil(t, source.ExpiresAt)

	c.expect(ctx, t, admin, http.MethodDelete, targetPath+"/inventory", nil, http.StatusNoContent)
	own = decodeJSON[permissionView](t, c.expect(ctx, t, user, http.MethodGet, ownPath, nil, http.StatusOK))
	require.Empty(t, own.Grants)
}
