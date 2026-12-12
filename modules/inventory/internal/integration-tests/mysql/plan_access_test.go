package mysql_tests

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"

	"inventory/internal/inventory/app"
	"inventory/internal/inventory/domain"
)

func TestPlanAccessEffectiveRolesAndIndependentSources(t *testing.T) {
	svc, _ := newOutboxService(t)
	ctx := t.Context()
	owner, member, planOwner := uuid.New(), uuid.New(), uuid.New()
	resource, err := svc.CreateOwnedInventory(ctx, owner, "Plan access")
	require.NoError(t, err)
	id := resource.ID()
	app.NewUserCheckingService(svc, knownUsers{
		ids: map[uuid.UUID]bool{
			owner:  true,
			member: true,
		},
	})
	require.NoError(t, svc.Grant(ctx, owner, id, member, domain.Viewer))
	first := domain.PlanAccessSnapshot{
		PlanID:       uuid.New(),
		Version:      1,
		AuthorizerID: owner,
		InventoryIDs: []uuid.UUID{id},
		Members: []domain.PlanAccessMember{
			{
				UserID: owner,
				Role:   domain.Owner,
			},
			{
				UserID: member,
				Role:   domain.Editor,
			},
			{
				UserID: planOwner,
				Role:   domain.Owner,
			},
		},
	}
	second := domain.PlanAccessSnapshot{
		PlanID:       uuid.New(),
		Version:      1,
		AuthorizerID: owner,
		InventoryIDs: []uuid.UUID{id},
		Members: []domain.PlanAccessMember{
			{
				UserID: owner,
				Role:   domain.Owner,
			},
			{
				UserID: member,
				Role:   domain.Viewer,
			},
		},
	}
	require.NoError(t, svc.ApplyPlanAccess(ctx, first))
	require.NoError(t, svc.ApplyPlanAccess(ctx, second))

	assertPlanRole(t, svc, member, id, domain.Editor)
	assertPlanRole(t, svc, planOwner, id, domain.Editor)
	assertPlanRole(t, svc, owner, id, domain.Owner)
	require.ErrorIs(t, svc.Grant(ctx, planOwner, id, member, domain.Owner), domain.ErrAccessDenied)
	require.NoError(t, svc.RenameInventory(app.WithActor(ctx, planOwner), id, "Shared rename"))
	members, err := svc.ListMembers(ctx, member, id)
	require.NoError(t, err)
	require.Len(t, members, 3)
	inventories, roles, err := svc.ListAccessibleInventoriesWithRoles(ctx, member)
	require.NoError(t, err)
	require.Len(t, inventories, 1)
	require.Equal(t, id, inventories[0].ID())
	require.Equal(t, string(domain.Editor), roles[id])

	require.NoError(t, svc.Revoke(ctx, owner, id, member))
	assertPlanRole(t, svc, member, id, domain.Editor)
	first.Version++
	first.Members = []domain.PlanAccessMember{
		{
			UserID: owner,
			Role:   domain.Owner,
		},
	}
	require.NoError(t, svc.ApplyPlanAccess(ctx, first))
	assertPlanRole(t, svc, member, id, domain.Viewer)
	assertPlanRole(t, svc, planOwner, id, "")
	require.NoError(t, svc.Grant(ctx, owner, id, member, domain.Editor))
	second.Version++
	second.InventoryIDs = nil
	require.NoError(t, svc.ApplyPlanAccess(ctx, second))
	assertPlanRole(t, svc, member, id, domain.Editor)
}

func TestPlanAccessStaleVersionsAndUnlink(t *testing.T) {
	svc, _ := newOutboxService(t)
	ctx := t.Context()
	owner, member := uuid.New(), uuid.New()
	first, err := svc.CreateOwnedInventory(ctx, owner, "First link")
	require.NoError(t, err)
	second, err := svc.CreateOwnedInventory(ctx, owner, "Second link")
	require.NoError(t, err)
	snapshot := domain.PlanAccessSnapshot{
		PlanID:       uuid.New(),
		Version:      1,
		AuthorizerID: owner,
		InventoryIDs: []uuid.UUID{first.ID()},
		Members: []domain.PlanAccessMember{
			{
				UserID: owner,
				Role:   domain.Owner,
			},
			{
				UserID: member,
				Role:   domain.Editor,
			},
		},
	}
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))

	replacement := snapshot
	replacement.Version = 3
	replacement.InventoryIDs = []uuid.UUID{second.ID()}
	replacement.Members = []domain.PlanAccessMember{
		{
			UserID: owner,
			Role:   domain.Owner,
		},
		{
			UserID: member,
			Role:   domain.Viewer,
		},
	}
	require.NoError(t, svc.ApplyPlanAccess(ctx, replacement))
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))
	snapshot.Version = 3
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))
	assertPlanRole(t, svc, member, first.ID(), "")
	assertPlanRole(t, svc, member, second.ID(), domain.Viewer)

	replacement.Version = 4
	replacement.InventoryIDs = nil
	require.NoError(t, svc.ApplyPlanAccess(ctx, replacement))
	snapshot.Version = 2
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))
	assertPlanRole(t, svc, member, first.ID(), "")
	assertPlanRole(t, svc, member, second.ID(), "")
}

func TestPlanAccessFiltersUnauthorizedLinksAndAdvancesVersion(t *testing.T) {
	svc, _ := newOutboxService(t)
	ctx := t.Context()
	owner, otherOwner, unrelatedOwner, member := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	first, err := svc.CreateOwnedInventory(ctx, owner, "Authorized link")
	require.NoError(t, err)
	second, err := svc.CreateOwnedInventory(ctx, otherOwner, "Other owner's inventory")
	require.NoError(t, err)
	third, err := svc.CreateOwnedInventory(ctx, unrelatedOwner, "Unrelated owner's inventory")
	require.NoError(t, err)
	app.NewUserCheckingService(
		svc,
		knownUsers{
			ids: map[uuid.UUID]bool{
				owner:          true,
				otherOwner:     true,
				unrelatedOwner: true,
			},
		},
	)
	require.NoError(t, svc.Grant(ctx, otherOwner, second.ID(), owner, domain.Editor))
	snapshot := domain.PlanAccessSnapshot{
		PlanID:       uuid.New(),
		Version:      1,
		AuthorizerID: owner,
		InventoryIDs: []uuid.UUID{first.ID(), second.ID(), third.ID(), uuid.New()},
		Members: []domain.PlanAccessMember{
			{
				UserID: owner,
				Role:   domain.Owner,
			},
			{
				UserID: otherOwner,
				Role:   domain.Owner,
			},
			{
				UserID: member,
				Role:   domain.Editor,
			},
		},
	}
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))
	assertPlanRole(t, svc, member, first.ID(), domain.Editor)
	assertPlanRole(t, svc, member, second.ID(), domain.Editor)
	assertPlanRole(t, svc, member, third.ID(), "")

	revocation := snapshot
	revocation.Version = 2
	revocation.Members = []domain.PlanAccessMember{
		{
			UserID: owner,
			Role:   domain.Owner,
		},
	}
	require.NoError(t, svc.ApplyPlanAccess(ctx, revocation))
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))
	assertPlanRole(t, svc, member, first.ID(), "")
	assertPlanRole(t, svc, member, second.ID(), "")
}

func TestPlanAccessLosesAuthorizingOwnerWithoutResurrection(t *testing.T) {
	svc, _ := newOutboxService(t)
	ctx := t.Context()
	owner, otherOwner, member := uuid.New(), uuid.New(), uuid.New()
	resource, err := svc.CreateOwnedInventory(ctx, owner, "Owner change")
	require.NoError(t, err)
	id := resource.ID()
	app.NewUserCheckingService(svc, knownUsers{
		ids: map[uuid.UUID]bool{
			owner:      true,
			otherOwner: true,
			member:     true,
		},
	})
	require.NoError(t, svc.Grant(ctx, owner, id, otherOwner, domain.Owner))
	require.NoError(t, svc.Grant(ctx, owner, id, member, domain.Viewer))
	snapshot := domain.PlanAccessSnapshot{
		PlanID:       uuid.New(),
		Version:      1,
		AuthorizerID: owner,
		InventoryIDs: []uuid.UUID{id},
		Members: []domain.PlanAccessMember{
			{
				UserID: owner,
				Role:   domain.Owner,
			},
			{
				UserID: member,
				Role:   domain.Editor,
			},
		},
	}
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))
	independent := snapshot
	independent.PlanID = uuid.New()
	independent.AuthorizerID = otherOwner
	independent.Members = []domain.PlanAccessMember{
		{
			UserID: otherOwner,
			Role:   domain.Owner,
		},
		{
			UserID: member,
			Role:   domain.Viewer,
		},
	}
	require.NoError(t, svc.ApplyPlanAccess(ctx, independent))

	require.NoError(t, svc.Grant(ctx, otherOwner, id, owner, domain.Editor))
	assertPlanRole(t, svc, member, id, domain.Viewer)
	snapshot.Version++
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))
	assertPlanRole(t, svc, member, id, domain.Viewer)
	require.NoError(t, svc.Grant(ctx, otherOwner, id, owner, domain.Owner))
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))
	assertPlanRole(t, svc, member, id, domain.Viewer)
	snapshot.Version++
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))
	assertPlanRole(t, svc, member, id, domain.Editor)
	require.NoError(t, svc.Revoke(ctx, otherOwner, id, owner))
	assertPlanRole(t, svc, member, id, domain.Viewer)
	require.NoError(t, svc.Revoke(ctx, otherOwner, id, member))
	assertPlanRole(t, svc, member, id, domain.Viewer)
}

func TestRevokeInheritedPlanGrantReturnsError(t *testing.T) {
	svc, _ := newOutboxService(t)
	ctx := t.Context()
	owner, member := uuid.New(), uuid.New()
	resource, err := svc.CreateOwnedInventory(ctx, owner, "Inherited revoke")
	require.NoError(t, err)
	app.NewUserCheckingService(svc, knownUsers{
		ids: map[uuid.UUID]bool{
			owner:  true,
			member: true,
		},
	})
	snapshot := domain.PlanAccessSnapshot{
		PlanID:       uuid.New(),
		Version:      1,
		AuthorizerID: owner,
		InventoryIDs: []uuid.UUID{resource.ID()},
		Members: []domain.PlanAccessMember{
			{
				UserID: owner,
				Role:   domain.Owner,
			},
			{
				UserID: member,
				Role:   domain.Viewer,
			},
		},
	}
	require.NoError(t, svc.ApplyPlanAccess(ctx, snapshot))
	require.ErrorIs(t, svc.Revoke(ctx, owner, resource.ID(), member), domain.ErrInheritedGrant)
	assertPlanRole(t, svc, member, resource.ID(), domain.Viewer)
}

func assertPlanRole(t *testing.T, svc *app.Service, user, inventory uuid.UUID, role domain.Role) {
	t.Helper()
	for _, required := range []domain.Role{domain.Viewer, domain.Editor, domain.Owner} {
		allowed, err := svc.Check(t.Context(), user, inventory, required)
		require.NoError(t, err)
		require.Equal(t, role.Allows(required), allowed, "effective %s for %s", required, user)
	}
}
