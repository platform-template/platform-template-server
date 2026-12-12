package mysql_tests

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"testing"
	"uuid"

	shoppingapi "shopping/api/server/internalapi"
	"shopping/internal/shopping/domain"
	handler "shopping/internal/shopping/infra/handlers/internalapi"
	shoppingdb "shopping/internal/shopping/infra/mysql"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

const weeklyStart = "2026-12-07"

func TestWeeklyListReusedAfterRenameAndCompletion(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, planID := uuid.New(), uuid.New()
	f.setPlanAccess(planID, owner, 1)
	const defaultName = "Покупки на 07.12–13.12.2026"
	manual, err := f.service.CreateList(ctx, owner, defaultName)
	require.NoError(t, err)
	listID, err := f.service.GetOrCreateWeeklyList(ctx, owner, planID, weeklyStart)
	require.NoError(t, err)
	require.NotEqual(t, manual.ID(), listID)
	list, err := f.service.GetList(ctx, owner, listID)
	require.NoError(t, err)
	require.Equal(t, defaultName, list.Name())
	require.NoError(t, f.service.RenameList(ctx, owner, listID, "Renamed"))

	demand, err := f.service.CreateManualDemand(ctx, owner, listID, uuid.New(), 5)
	require.NoError(t, err)
	operation, inventory := uuid.New(), uuid.New()
	require.NoError(t, f.service.ConfirmPurchase(ctx, owner, listID, operation, demand.Data().ID, inventory, 5))
	require.NoError(t, f.service.ConfirmReplenishment(ctx, domain.Replenishment{
		OperationID: operation,
		InventoryID: inventory,
		ProductID:   demand.Data().ProductID,
		Quantity:    5,
	}))
	lists, err := f.service.ListLists(ctx, owner)
	require.NoError(t, err)
	require.Len(t, lists, 2)
	for _, item := range lists {
		if item.ID() == listID {
			require.True(t, item.Completed())
		}
	}

	reused, err := f.service.GetOrCreateWeeklyList(ctx, owner, planID, weeklyStart)
	require.NoError(t, err)
	require.Equal(t, listID, reused)
	list, err = f.service.GetList(ctx, owner, listID)
	require.NoError(t, err)
	require.Equal(t, "Renamed", list.Name())
}

func TestWeeklyListIsUniquePerPlanAndWeek(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, firstPlan, secondPlan := uuid.New(), uuid.New(), uuid.New()
	f.setPlanAccess(firstPlan, owner, 1)
	f.setPlanAccess(secondPlan, owner, 1)
	first, err := f.service.GetOrCreateWeeklyList(ctx, owner, firstPlan, weeklyStart)
	require.NoError(t, err)
	otherWeek, err := f.service.GetOrCreateWeeklyList(ctx, owner, firstPlan, "2026-12-14")
	require.NoError(t, err)
	otherPlan, err := f.service.GetOrCreateWeeklyList(ctx, owner, secondPlan, weeklyStart)
	require.NoError(t, err)

	require.NotEqual(t, first, otherWeek)
	require.NotEqual(t, first, otherPlan)
	require.NotEqual(t, otherWeek, otherPlan)
	lists, err := f.service.ListLists(ctx, owner)
	require.NoError(t, err)
	require.Len(t, lists, 3)
}

func TestWeeklyListConcurrentRetriesCreateOneList(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, planID := uuid.New(), uuid.New()
	f.setPlanAccess(planID, owner, 1)
	const count = 6
	type result struct {
		id  uuid.UUID
		err error
	}
	start := make(chan struct{})
	results := make(chan result, count)
	var group sync.WaitGroup
	for range count {
		group.Go(func() {
			<-start
			requestCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			id, err := f.service.GetOrCreateWeeklyList(requestCtx, owner, planID, weeklyStart)
			results <- result{
				id:  id,
				err: err,
			}
		})
	}
	close(start)
	group.Wait()
	close(results)

	var winner uuid.UUID
	for reply := range results {
		require.NoError(t, reply.err)
		require.NotEqual(t, uuid.Nil(), reply.id)
		if winner == uuid.Nil() {
			winner = reply.id
		}
		require.Equal(t, winner, reply.id)
	}
	lists, err := f.service.ListLists(ctx, owner)
	require.NoError(t, err)
	require.Len(t, lists, 1)
	members, err := f.service.ListMembers(ctx, owner, winner)
	require.NoError(t, err)
	require.Len(t, members, 1)
	require.Equal(t, domain.Owner, members[0].Role())
	var auditCount int
	require.NoError(t, f.client.QueryRowContext(
		ctx, "test.audit.count", "SELECT COUNT(*) FROM event_outbox",
	).Scan(&auditCount))
	require.Equal(t, 1, auditCount)
}

func TestWeeklyListConcurrentActorsDoNotReceiveHiddenGrants(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	first, second, planID := uuid.New(), uuid.New(), uuid.New()
	f.setPlanAccess(planID, first, 1)
	type result struct {
		actor uuid.UUID
		id    uuid.UUID
		err   error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var group sync.WaitGroup
	for _, actor := range []uuid.UUID{first, second} {
		group.Go(func() {
			<-start
			requestCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			id, err := f.service.GetOrCreateWeeklyList(requestCtx, actor, planID, weeklyStart)
			results <- result{
				actor: actor,
				id:    id,
				err:   err,
			}
		})
	}
	close(start)
	group.Wait()
	close(results)

	var allowed, denied int
	for reply := range results {
		if reply.err != nil {
			require.ErrorIs(t, reply.err, domain.ErrAccessDenied)
			require.Equal(t, uuid.Nil(), reply.id)
			denied++
			lists, err := f.service.ListLists(ctx, reply.actor)
			require.NoError(t, err)
			require.Empty(t, lists)
			continue
		}
		allowed++
		members, err := f.service.ListMembers(ctx, reply.actor, reply.id)
		require.NoError(t, err)
		require.Len(t, members, 1)
		require.Equal(t, reply.actor, members[0].UserID())
	}
	require.Equal(t, 1, allowed)
	require.Equal(t, 1, denied)
}

func TestWeeklyListRollbackIncludesLinkAndAudit(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, planID := uuid.New(), uuid.New()
	f.setPlanAccess(planID, owner, 1)
	failure := errors.New("rollback")
	var rolledBack uuid.UUID
	err := f.unit.ExecuteWithRepositoryProvider(ctx, func(_ *shoppingdb.RepositoryProvider) error {
		var err error
		rolledBack, err = f.service.GetOrCreateWeeklyList(ctx, owner, planID, weeklyStart)
		if err != nil {
			return err
		}
		return failure
	})
	require.ErrorIs(t, err, failure)
	_, err = f.service.GetList(ctx, owner, rolledBack)
	require.ErrorIs(t, err, domain.ErrListNotFound)
	var auditCount int
	require.NoError(t, f.client.QueryRowContext(
		ctx, "test.audit.count", "SELECT COUNT(*) FROM event_outbox",
	).Scan(&auditCount))
	require.Zero(t, auditCount)

	created, err := f.service.GetOrCreateWeeklyList(ctx, owner, planID, weeklyStart)
	require.NoError(t, err)
	require.NotEqual(t, rolledBack, created)
}

func TestEnsureWeeklyListGRPCRequiresPlanEditor(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, editor, viewer, stranger, planID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	f.setPlanAccess(planID, owner, 1,
		domain.PlanAccessMember{
			UserID: editor,
			Role:   domain.Editor,
		},
		domain.PlanAccessMember{
			UserID: viewer,
			Role:   domain.Viewer,
		},
	)
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	shoppingapi.RegisterShoppingServiceServer(server, handler.NewHandler(f.service, slog.Default()))
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient(
		"passthrough:///shopping",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	client := shoppingapi.NewShoppingServiceClient(conn)
	request := &shoppingapi.EnsureWeeklyListRequest{
		UserId:    owner.String(),
		PlanId:    planID.String(),
		WeekStart: weeklyStart,
	}
	created, err := client.EnsureWeeklyList(ctx, request)
	require.NoError(t, err)
	listID, err := uuid.Parse(created.GetListId())
	require.NoError(t, err)
	require.NoError(t, f.service.Grant(ctx, owner, listID, stranger, domain.Editor))

	for _, actor := range []uuid.UUID{owner, editor} {
		request.UserId = actor.String()
		reused, err := client.EnsureWeeklyList(ctx, request)
		require.NoError(t, err)
		require.Equal(t, created.GetListId(), reused.GetListId())
	}
	for _, actor := range []uuid.UUID{viewer, stranger} {
		request.UserId = actor.String()
		reused, err := client.EnsureWeeklyList(ctx, request)
		require.Equal(t, codes.PermissionDenied, status.Code(err))
		require.Nil(t, reused)
	}
	f.setPlanAccess(planID, owner, 2)
	request.UserId = editor.String()
	_, err = client.EnsureWeeklyList(ctx, request)
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	request.UserId = owner.String()
	request.WeekStart = "2026-12-08"
	_, err = client.EnsureWeeklyList(ctx, request)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	request.WeekStart = weeklyStart
	request.PlanId = "bad-id"
	_, err = client.EnsureWeeklyList(ctx, request)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	request.PlanId = planID.String()
	request.UserId = uuid.Nil().String()
	_, err = client.EnsureWeeklyList(ctx, request)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
