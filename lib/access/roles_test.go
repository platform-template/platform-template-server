package access

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

type roleGrant struct {
	id, resourceType, user, role string
}

//nolint:revive // Matches generated protobuf getter.
func (g roleGrant) GetResourceId() string   { return g.id }
func (g roleGrant) GetResourceType() string { return g.resourceType }

//nolint:revive // Matches generated protobuf getter.
func (g roleGrant) GetUserId() string { return g.user }
func (g roleGrant) GetRole() string   { return g.role }

func TestParseRoles(t *testing.T) {
	userID, resourceID := uuid.New(), uuid.New()
	valid := roleGrant{resourceID.String(), "inventory", userID.String(), "viewer"}

	t.Run("valid roles", func(t *testing.T) {
		editorID, ownerID := uuid.New(), uuid.New()
		editor, owner := valid, valid
		editor.id, editor.role = editorID.String(), "editor"
		owner.id, owner.role = ownerID.String(), "owner"

		roles, err := ParseRoles([]roleGrant{valid, editor, owner}, userID, "inventory")

		require.NoError(t, err)
		require.Equal(t, ResourceRoles{resourceID: "viewer", editorID: "editor", ownerID: "owner"}, roles)
		require.ElementsMatch(t, []uuid.UUID{resourceID, editorID, ownerID}, roles.IDs())
	})

	for _, tc := range []struct {
		name   string
		grants []roleGrant
	}{
		{"foreign user", []roleGrant{{valid.id, valid.resourceType, uuid.New().String(), valid.role}}},
		{"foreign type", []roleGrant{{valid.id, "recipe", valid.user, valid.role}}},
		{"invalid role", []roleGrant{{valid.id, valid.resourceType, valid.user, "admin"}}},
		{"invalid id", []roleGrant{{"bad", valid.resourceType, valid.user, valid.role}}},
		{"nil id", []roleGrant{{uuid.Nil().String(), valid.resourceType, valid.user, valid.role}}},
		{"duplicate", []roleGrant{valid, valid}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roles, err := ParseRoles(tc.grants, userID, "inventory")
			require.Error(t, err)
			require.Nil(t, roles)
		})
	}
}
