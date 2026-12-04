package mysql_tests

import (
	"context"
	"sync"
	"testing"
	"uuid"

	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"

	"github.com/stretchr/testify/require"
)

type knownUsers map[uuid.UUID]bool

func (u knownUsers) UserExists(_ context.Context, id uuid.UUID) (bool, error) { return u[id], nil }

func TestLocalPlanMembershipLifecycle(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, member, unknown := uuid.New(), uuid.New(), uuid.New()
	id := f.createPlan(t, owner)
	svc := app.NewUserCheckingService(f.service, knownUsers{owner: true, member: true})
	grants, err := svc.ListMembers(ctx, owner, id)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	require.Equal(t, owner, grants[0].UserID())
	require.Equal(t, domain.Owner, grants[0].Role())
	require.ErrorIs(t, svc.Grant(ctx, owner, id, unknown, domain.Viewer), domain.ErrInvalidGrant)
	require.ErrorIs(t, svc.Grant(ctx, owner, id, owner, domain.Editor), domain.ErrSelfRoleChange)
	require.ErrorIs(t, svc.Revoke(ctx, owner, id, owner), domain.ErrSelfRoleChange)
	require.NoError(t, svc.Grant(ctx, owner, id, member, domain.Viewer))
	_, err = svc.GetPlan(ctx, member, id)
	require.NoError(t, err)
	require.ErrorIs(t, svc.RenamePlan(ctx, member, id, "Forbidden"), domain.ErrPlanNotFound)
	require.ErrorIs(t, svc.Grant(ctx, member, id, member, domain.Owner), domain.ErrAccessDenied)
	require.NoError(t, svc.Grant(ctx, owner, id, member, domain.Editor))
	require.NoError(t, svc.RenamePlan(ctx, member, id, "Shared plan"))
	plans, roles, err := svc.ListPlansWithRoles(ctx, member)
	require.NoError(t, err)
	require.Len(t, plans, 1)
	require.Equal(t, "editor", roles[id])
	require.NoError(t, svc.Revoke(ctx, owner, id, member))
	_, err = svc.GetPlan(ctx, member, id)
	require.ErrorIs(t, err, domain.ErrPlanNotFound)
	_, err = svc.ListMembers(ctx, member, id)
	require.ErrorIs(t, err, domain.ErrAccessDenied)
}

func TestConcurrentPlanOwnersCannotRevokeEachOther(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	first, second := uuid.New(), uuid.New()
	id := f.createPlan(t, first)
	svc := app.NewUserCheckingService(f.service, knownUsers{first: true, second: true})
	require.NoError(t, svc.Grant(ctx, first, id, second, domain.Owner))
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, pair := range [][2]uuid.UUID{{first, second}, {second, first}} {
		wg.Add(1)
		go func(actor, target uuid.UUID) {
			defer wg.Done()
			<-start
			opCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			results <- svc.Revoke(opCtx, actor, id, target)
		}(pair[0], pair[1])
	}
	close(start)
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
			continue
		}
		require.ErrorIs(t, err, domain.ErrAccessDenied)
	}
	require.Equal(t, 1, successes)
	allowedFirst, err := svc.Check(ctx, first, id, domain.Owner)
	require.NoError(t, err)
	allowedSecond, err := svc.Check(ctx, second, id, domain.Owner)
	require.NoError(t, err)
	require.NotEqual(t, allowedFirst, allowedSecond)
}
