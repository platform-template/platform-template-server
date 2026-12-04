package mysql_tests

import (
	auditevents "audit/api/events"
	"context"
	"inventory/internal/inventory/app"
	"inventory/internal/inventory/domain"
	notificationsevents "notifications/api/events"
	"sync"
	"testing"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
)

func TestLocalMembershipLifecycle(t *testing.T) {
	svc, _ := newOutboxService(t)
	ctx := t.Context()
	owner, member, outsider := uuid.New(), uuid.New(), uuid.New()
	resource, err := svc.CreateOwnedInventory(ctx, owner, "Membership fixture")
	require.NoError(t, err)
	id := resource.ID()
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
	_, err = svc.GetInventory(ctx, id)
	require.ErrorIs(t, err, domain.ErrInventoryNotFound)
	_, err = svc.GetInventory(app.WithActor(ctx, member), id)
	require.NoError(t, err)
	require.ErrorIs(
		t,
		svc.RenameInventory(app.WithActor(ctx, member), id, "Forbidden rename"),
		domain.ErrInventoryNotFound,
	)
	require.ErrorIs(t, svc.Grant(ctx, member, id, member, domain.Owner), domain.ErrAccessDenied)

	require.NoError(t, svc.Grant(ctx, owner, id, member, domain.Editor))
	require.NoError(t, svc.RenameInventory(app.WithActor(ctx, member), id, "Shared rename"))

	require.NoError(t, svc.Revoke(ctx, owner, id, member))
	require.NoError(t, svc.Revoke(ctx, owner, id, member))
	_, err = svc.GetInventory(app.WithActor(ctx, member), id)
	require.ErrorIs(t, err, domain.ErrInventoryNotFound)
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
	svc, _ := newOutboxService(t)
	ctx := t.Context()
	first, second := uuid.New(), uuid.New()
	resource, err := svc.CreateOwnedInventory(ctx, first, "Concurrent membership")
	require.NoError(t, err)
	id := resource.ID()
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
