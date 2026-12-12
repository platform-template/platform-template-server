package mysql_tests

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"
	"uuid"

	mealplannerevents "mealplanner/api/events"
	"shopping/internal/shopping/domain"
	handler "shopping/internal/shopping/infra/handlers/events"
	shoppingdb "shopping/internal/shopping/infra/mysql"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
)

func TestWeeklyListInheritsPlanOwnershipAndMembers(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, coOwner, editor, viewer, plan := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f.setPlanAccess(plan, owner, 1,
		domain.PlanAccessMember{
			UserID: coOwner,
			Role:   domain.Owner,
		},
		domain.PlanAccessMember{
			UserID: editor,
			Role:   domain.Editor,
		},
		domain.PlanAccessMember{
			UserID: viewer,
			Role:   domain.Viewer,
		},
	)
	listID, err := f.service.GetOrCreateWeeklyList(ctx, editor, plan, weeklyStart)
	require.NoError(t, err)
	list, err := f.service.GetList(ctx, owner, listID)
	require.NoError(t, err)
	require.Equal(t, plan, list.WeeklyPlanID())
	require.NoError(t, f.service.RenameList(ctx, editor, listID, "Plan list"))
	require.ErrorIs(t, f.service.RenameList(ctx, viewer, listID, "Forbidden rename"), domain.ErrListNotFound)
	assertWeeklyRole(t, f, owner, listID, domain.Owner)
	assertWeeklyRole(t, f, coOwner, listID, domain.Owner)
	assertWeeklyRole(t, f, editor, listID, domain.Editor)
	assertWeeklyRole(t, f, viewer, listID, domain.Viewer)

	var directCount int
	require.NoError(t, f.client.QueryRowContext(ctx, "test.weekly.direct_count",
		"SELECT COUNT(*) FROM shopping_list_members WHERE list_id=?", listID[:]).Scan(&directCount))
	require.Zero(t, directCount)
	members, err := f.service.ListMembers(ctx, viewer, listID)
	require.NoError(t, err)
	require.Len(t, members, 4)
	require.ErrorIs(t, f.service.Revoke(ctx, owner, listID, editor), domain.ErrInheritedGrant)
	require.ErrorIs(t, f.service.Grant(ctx, editor, listID, viewer, domain.Owner), domain.ErrAccessDenied)
	require.ErrorIs(t, f.service.Grant(ctx, coOwner, listID, coOwner, domain.Owner), domain.ErrSelfRoleChange)
	manualID := f.createList(t, owner)
	assertWeeklyRole(t, f, coOwner, manualID, "")
	lists, err := f.service.ListWeeklyLists(ctx, plan)
	require.NoError(t, err)
	require.Len(t, lists, 1)
	require.Equal(t, listID, lists[0].ID())
	require.Equal(t, "Plan list", lists[0].Name())
}

func TestPlanAccessEventsPreserveDirectGrantsAndRejectStaleSnapshots(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, member, plan := uuid.New(), uuid.New(), uuid.New()
	initial := f.setPlanAccess(plan, owner, 1,
		domain.PlanAccessMember{
			UserID: member,
			Role:   domain.Editor,
		},
	)
	first, err := f.service.GetOrCreateWeeklyList(ctx, member, plan, weeklyStart)
	require.NoError(t, err)
	second, err := f.service.GetOrCreateWeeklyList(ctx, owner, plan, "2026-12-14")
	require.NoError(t, err)
	require.NoError(t, f.service.Grant(ctx, owner, first, member, domain.Viewer))

	wrapped, err := handler.WithInbox(handler.NewHandler(slog.Default(), f.service), f.unit, "plan-access-test")
	require.NoError(t, err)
	payload := &mealplannerevents.MealPlanAccessChanged{
		PlanId:  plan.String(),
		Version: 2,
		OwnerId: owner.String(),
		Members: []*mealplannerevents.MealPlanAccessMember{
			{
				UserId: owner.String(),
				Role:   string(domain.Owner),
			},
		},
	}
	envelope, err := event.New(ctx, "mealplanner", "MealPlanAccessChanged", payload)
	require.NoError(t, err)
	require.NoError(t, wrapped.Handle(ctx, envelope))
	require.NoError(t, wrapped.Handle(ctx, envelope))
	require.NoError(t, f.service.ApplyPlanAccess(ctx, initial))

	assertWeeklyRole(t, f, member, first, domain.Viewer)
	assertWeeklyRole(t, f, member, second, "")
	_, err = f.service.GetOrCreateWeeklyList(ctx, member, plan, "2026-12-21")
	require.ErrorIs(t, err, domain.ErrAccessDenied)
	lists, roles, err := f.service.ListListsWithRoles(ctx, member)
	require.NoError(t, err)
	require.Len(t, lists, 1)
	require.Equal(t, first, lists[0].ID())
	require.Equal(t, string(domain.Viewer), roles[first])
	require.NoError(t, f.service.Revoke(ctx, owner, first, member))
	assertWeeklyRole(t, f, member, first, "")
}

func TestWeeklyListAuthoritativeDenialCommitsLatestACL(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, editor, plan := uuid.New(), uuid.New(), uuid.New()
	f.setPlanAccess(plan, owner, 1,
		domain.PlanAccessMember{
			UserID: editor,
			Role:   domain.Editor,
		},
	)
	listID, err := f.service.GetOrCreateWeeklyList(ctx, editor, plan, weeklyStart)
	require.NoError(t, err)
	assertWeeklyRole(t, f, editor, listID, domain.Editor)

	f.setPlanAccess(plan, owner, 2)
	_, err = f.service.GetOrCreateWeeklyList(ctx, editor, plan, weeklyStart)
	require.ErrorIs(t, err, domain.ErrAccessDenied)
	assertWeeklyRole(t, f, editor, listID, "")
	_, err = f.service.GetOrCreateWeeklyList(ctx, editor, plan, "2026-12-14")
	require.ErrorIs(t, err, domain.ErrAccessDenied)
	lists, err := f.service.ListWeeklyLists(ctx, plan)
	require.NoError(t, err)
	require.Len(t, lists, 1)
}

func TestWeeklyListMissingPlanAccessCannotCreateList(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, plan := uuid.New(), uuid.New()
	list, err := f.service.GetOrCreateWeeklyList(ctx, owner, plan, weeklyStart)
	require.ErrorIs(t, err, domain.ErrAccessDenied)
	require.Equal(t, uuid.Nil(), list)
	assertNoWeeklyLists(t, f)
}

func TestPlanAccessSnapshotSerializesWithDirectGrant(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, coOwner, editor, target, plan := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f.setPlanAccess(plan, owner, 1,
		domain.PlanAccessMember{
			UserID: coOwner,
			Role:   domain.Owner,
		},
		domain.PlanAccessMember{
			UserID: editor,
			Role:   domain.Editor,
		},
	)
	listID, err := f.service.GetOrCreateWeeklyList(ctx, owner, plan, weeklyStart)
	require.NoError(t, err)
	allowed, err := f.service.Check(ctx, coOwner, listID, domain.Owner)
	require.NoError(t, err)
	require.True(t, allowed, "co-owner should have effective owner access before revocation")

	revoked := domain.PlanAccessSnapshot{
		PlanID:  plan,
		OwnerID: owner,
		Version: 2,
		Members: []domain.PlanAccessMember{
			{
				UserID: owner,
				Role:   domain.Owner,
			},
			{
				UserID: editor,
				Role:   domain.Editor,
			},
		},
	}
	release, applied := holdPlanAccessUpdate(t, f, revoked)
	allowed, err = f.service.Check(ctx, coOwner, listID, domain.Owner)
	require.NoError(t, err)
	require.True(t, allowed, "uncommitted plan revocation must not leak to ordinary reads")
	grantDone := make(chan error, 1)
	go func() { grantDone <- f.service.Grant(ctx, coOwner, listID, target, domain.Viewer) }()
	assertBlockedUntilRelease(t, grantDone)
	release()
	require.NoError(t, waitForResult(t, applied))
	require.ErrorIs(t, waitForResult(t, grantDone), domain.ErrAccessDenied)
}

func TestPlanAccessSnapshotSerializesWithDirectRevoke(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, coOwner, editor, plan := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f.setPlanAccess(plan, owner, 1,
		domain.PlanAccessMember{
			UserID: coOwner,
			Role:   domain.Owner,
		},
		domain.PlanAccessMember{
			UserID: editor,
			Role:   domain.Editor,
		},
	)
	listID, err := f.service.GetOrCreateWeeklyList(ctx, owner, plan, weeklyStart)
	require.NoError(t, err)
	allowed, err := f.service.Check(ctx, coOwner, listID, domain.Owner)
	require.NoError(t, err)
	require.True(t, allowed, "co-owner should have effective owner access before revocation")

	revoked := domain.PlanAccessSnapshot{
		PlanID:  plan,
		OwnerID: owner,
		Version: 2,
		Members: []domain.PlanAccessMember{
			{
				UserID: owner,
				Role:   domain.Owner,
			},
			{
				UserID: editor,
				Role:   domain.Editor,
			},
		},
	}
	release, applied := holdPlanAccessUpdate(t, f, revoked)
	allowed, err = f.service.Check(ctx, coOwner, listID, domain.Owner)
	require.NoError(t, err)
	require.True(t, allowed, "uncommitted plan revocation must not leak to ordinary reads")
	revokeDone := make(chan error, 1)
	go func() { revokeDone <- f.service.Revoke(ctx, coOwner, listID, editor) }()
	assertBlockedUntilRelease(t, revokeDone)
	release()
	require.NoError(t, waitForResult(t, applied))
	require.ErrorIs(t, waitForResult(t, revokeDone), domain.ErrAccessDenied)
}

//nolint:gocritic
func holdPlanAccessUpdate(
	t *testing.T,
	f fixture,
	snapshot domain.PlanAccessSnapshot,
) (func(), <-chan error) {
	t.Helper()
	holdCtx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	ready := make(chan struct{})
	release := make(chan struct{})
	result := make(chan error, 1)
	var once sync.Once
	unlock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unlock)
	go func() {
		err := f.unit.ExecuteWithRepositoryProvider(holdCtx, func(p *shoppingdb.RepositoryProvider) error {
			if err := p.Grant(holdCtx).ApplyPlanAccess(snapshot); err != nil {
				return err
			}
			close(ready)
			<-release
			return nil
		})
		result <- err
	}()
	select {
	case <-ready:
		return unlock, result
	case err := <-result:
		require.NoError(t, err)
		t.Fatal("plan access update finished before acquiring its locks")
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for plan access update to acquire locks")
	}
	return unlock, result
}

func assertBlockedUntilRelease(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("direct membership operation completed before plan snapshot committed: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
}

func waitForResult(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for concurrent membership operation")
		return nil
	}
}

func assertWeeklyRole(t *testing.T, f fixture, user, list uuid.UUID, role domain.Role) {
	t.Helper()
	for _, required := range []domain.Role{domain.Owner, domain.Editor, domain.Viewer} {
		allowed, err := f.service.Check(t.Context(), user, list, required)
		require.NoError(t, err)
		require.Equal(t, role.Allows(required), allowed)
	}
}
