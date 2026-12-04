package domain

import (
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"
)

func TestRoleAllowsRequiredCapability(t *testing.T) {
	require.True(t, Owner.Allows(Editor))
	require.True(t, Editor.Allows(Viewer))
	require.False(t, Viewer.Allows(Editor))
	require.False(t, Owner.Allows(Role("invalid")))
	require.False(t, Role("").Allows(Role("")))
}

func TestGrantProtectsLastOwnerAndOwnRole(t *testing.T) {
	resource := uuid.New()
	owner := uuid.New()
	grant, err := NewGrant(resource, owner, Owner, owner, time.Now())
	require.NoError(t, err)
	require.ErrorIs(t, grant.ChangeRole(uuid.New(), Editor, 1), ErrLastOwner)
	require.ErrorIs(t, grant.Remove(uuid.New(), 1), ErrLastOwner)
	require.ErrorIs(t, grant.ChangeRole(owner, Editor, 2), ErrSelfRoleChange)
	require.ErrorIs(t, grant.Remove(owner, 2), ErrSelfRoleChange)
	require.NoError(t, grant.ChangeRole(uuid.New(), Editor, 2))
	require.Equal(t, Editor, grant.Role())
}
