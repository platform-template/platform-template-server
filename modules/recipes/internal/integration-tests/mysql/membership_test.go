package mysql_tests

import (
	auditevents "audit/api/events"
	"context"
	notificationsevents "notifications/api/events"
	"recipes/internal/recipes/app"
	"recipes/internal/recipes/domain"
	"sync"
	"testing"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"

	"log/slog"
	internalapi "recipes/api/server/internalapi"
	internalhandler "recipes/internal/recipes/infra/handlers/internalapi"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type knownUsers struct{ ids map[uuid.UUID]bool }

func (u knownUsers) UserExists(_ context.Context, id uuid.UUID) (bool, error) { return u.ids[id], nil }

func TestLocalMembershipLifecycle(t *testing.T) {
	ctx, client, unit := newRecipeDatabase(t)
	product := uuid.New()
	svc := newRecipeService(t, unit, product)
	owner, member, outsider := uuid.New(), uuid.New(), uuid.New()
	input := domain.RecipeData{
		Name:        "Membership recipe",
		Servings:    1,
		Ingredients: []domain.Ingredient{{ProductID: product, Quantity: 5}},
	}
	resource, err := svc.CreateRecipe(ctx, owner, input)
	require.NoError(t, err)
	id := resource.Data().ID
	app.NewUserCheckingService(svc, knownUsers{ids: map[uuid.UUID]bool{owner: true, member: true}})
	members, err := svc.ListMembers(ctx, owner, id)
	require.NoError(t, err)
	require.Len(t, members, 1)
	require.Equal(t, owner, members[0].UserID())
	require.Equal(t, domain.Owner, members[0].Role())
	require.Equal(t, owner, members[0].GrantedBy())
	require.ErrorIs(t, svc.Grant(ctx, owner, id, outsider, domain.Viewer), domain.ErrInvalidGrant)
	require.ErrorIs(t, svc.Grant(ctx, outsider, id, member, domain.Viewer), domain.ErrAccessDenied)
	require.ErrorIs(t, svc.Grant(ctx, owner, id, owner, domain.Editor), domain.ErrSelfRoleChange)
	require.ErrorIs(t, svc.Revoke(ctx, owner, id, owner), domain.ErrSelfRoleChange)

	require.NoError(t, svc.Grant(ctx, owner, id, member, domain.Viewer))
	require.NoError(t, svc.Grant(ctx, owner, id, member, domain.Viewer))
	members, err = svc.ListMembers(ctx, member, id)
	require.NoError(t, err)
	require.Len(t, members, 2)
	_, err = svc.GetRecipe(ctx, member, id)
	require.NoError(t, err)
	require.ErrorIs(t, svc.ReviseRecipe(ctx, member, id, input), domain.ErrRecipeNotFound)
	rpc := internalhandler.NewHandler(svc, slog.Default())
	request := &internalapi.GetRecipeSnapshotRequest{UserId: member.String(), RecipeId: id.String(), Servings: 2}
	snapshot, err := rpc.GetRecipeSnapshot(ctx, request)
	require.NoError(t, err)
	require.EqualValues(t, 10, snapshot.GetIngredients()[0].GetQuantity())
	require.ErrorIs(t, svc.Grant(ctx, member, id, member, domain.Owner), domain.ErrAccessDenied)

	require.NoError(t, svc.Grant(ctx, owner, id, member, domain.Editor))
	input.Name = "Shared rename"
	require.NoError(t, svc.ReviseRecipe(ctx, member, id, input))

	require.NoError(t, svc.Revoke(ctx, owner, id, member))
	require.NoError(t, svc.Revoke(ctx, owner, id, member))
	_, err = svc.GetRecipe(ctx, member, id)
	require.ErrorIs(t, err, domain.ErrRecipeNotFound)
	_, err = rpc.GetRecipeSnapshot(ctx, request)
	require.Equal(t, codes.NotFound, status.Code(err))
	_, err = svc.ListMembers(ctx, member, id)
	require.ErrorIs(t, err, domain.ErrAccessDenied)

	rows, err := client.QueryContext(ctx, "test.membership.events", "SELECT payload FROM event_outbox ORDER BY id")
	require.NoError(t, err)
	defer rows.Close()
	auditActions := make([]string, 0)
	noticeActions := make([]string, 0)
	noticeKeys := make(map[string]bool)
	for rows.Next() {
		var payload []byte
		require.NoError(t, rows.Scan(&payload))
		envelope, err := event.Unmarshal(payload)
		require.NoError(t, err)
		switch envelope.Type() {
		case "AuditRecordRequested":
			var record auditevents.AuditRecordRequested
			require.NoError(t, envelope.UnmarshalPayload(&record))
			if record.GetTargetId() == id.String() && record.GetTargetType() == "resource_access" {
				auditActions = append(auditActions, record.GetAction())
			}
		case "NotificationRequested":
			var notice notificationsevents.NotificationRequested
			require.NoError(t, envelope.UnmarshalPayload(&notice))
			if notice.GetUserId() == member.String() && notice.GetBody() == "Resource: "+id.String() {
				noticeActions = append(noticeActions, notice.GetKind())
				require.NotEmpty(t, notice.GetIdempotencyKey())
				require.False(t, noticeKeys[notice.GetIdempotencyKey()])
				noticeKeys[notice.GetIdempotencyKey()] = true
			}
		}
	}
	require.NoError(t, rows.Err())
	require.Equal(
		t,
		[]string{"access.owner_registered", "access.granted", "access.role_changed", "access.revoked"},
		auditActions,
	)
	require.Equal(t, []string{"access.granted", "access.role_changed", "access.revoked"}, noticeActions)
}

func TestConcurrentOwnersCannotRemoveEachOther(t *testing.T) {
	ctx, _, unit := newRecipeDatabase(t)
	product := uuid.New()
	svc := newRecipeService(t, unit, product)
	first, second := uuid.New(), uuid.New()
	resource, err := svc.CreateRecipe(
		ctx,
		first,
		domain.RecipeData{
			Name:        "Concurrent membership",
			Servings:    1,
			Ingredients: []domain.Ingredient{{ProductID: product, Quantity: 5}},
		},
	)
	require.NoError(t, err)
	id := resource.Data().ID
	app.NewUserCheckingService(svc, knownUsers{ids: map[uuid.UUID]bool{first: true, second: true}})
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

	var successes, denials int
	for err := range results {
		if err == nil {
			successes++
			continue
		}
		require.ErrorIs(t, err, domain.ErrAccessDenied)
		denials++
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, denials)
	firstAllowed, err := svc.Check(ctx, first, id, domain.Owner)
	require.NoError(t, err)
	secondAllowed, err := svc.Check(ctx, second, id, domain.Owner)
	require.NoError(t, err)
	require.NotEqual(t, firstAllowed, secondAllowed)
}
