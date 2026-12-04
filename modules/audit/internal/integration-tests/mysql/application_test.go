package mysql_tests

import (
	"testing"
	"time"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/stretchr/testify/require"

	"audit/internal/audit/app"
	"audit/internal/audit/domain"
	auditmysql "audit/internal/audit/infra/mysql"
)

const (
	applicationModule = "application_test"
	applicationAction = "application.login"
)

func newAuditService() *app.Service {
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(testClient), auditmysql.NewRepositoryProvider)
	return app.NewService(unit)
}

func TestAuditApplicationRecordsEntryAndCopiesMetadata(t *testing.T) {
	svc := newAuditService()
	actor := uuid.New()
	metadata := []byte(`{"source":"test"}`)
	input := app.RecordAuditEntryInput{
		EventID:    uuid.New().String(),
		ActorID:    &actor,
		ModuleKey:  applicationModule,
		Action:     applicationAction,
		Metadata:   metadata,
		OccurredAt: time.Now(),
	}

	entry, err := svc.RecordAuditEntry(t.Context(), input)

	require.NoError(t, err)
	require.False(t, entry.Data().RecordedAt.IsZero())
	metadata[0] = 'x'
	require.JSONEq(t, `{"source":"test"}`, string(entry.Data().Metadata))
	found, err := svc.GetAuditEntry(t.Context(), input.EventID)
	require.NoError(t, err)
	require.Equal(t, input.EventID, found.Data().EventID)
	require.JSONEq(t, `{"source":"test"}`, string(found.Data().Metadata))
}

func TestAuditApplicationRejectsDuplicateEvent(t *testing.T) {
	svc := newAuditService()
	input := app.RecordAuditEntryInput{
		EventID:    uuid.New().String(),
		ModuleKey:  applicationModule,
		Action:     applicationAction,
		OccurredAt: time.Now(),
		Metadata:   []byte(`{"source":"test"}`),
	}
	_, err := svc.RecordAuditEntry(t.Context(), input)
	require.NoError(t, err)
	input.Metadata = []byte(`{}`)

	_, err = svc.RecordAuditEntry(t.Context(), input)

	require.ErrorIs(t, err, domain.ErrAuditEntryDuplicate)
}

func TestAuditApplicationMissingEntry(t *testing.T) {
	svc := newAuditService()

	_, err := svc.GetAuditEntry(t.Context(), "missing:"+uuid.New().String())

	require.ErrorIs(t, err, domain.ErrAuditEntryNotFound)
}

func TestAuditApplicationReturnsEmptyList(t *testing.T) {
	svc := newAuditService()
	actor := uuid.New()

	entries, err := svc.ListAuditEntries(t.Context(), domain.AuditFilter{ActorID: &actor})

	require.NoError(t, err)
	require.NotNil(t, entries)
	require.Empty(t, entries)
}

func TestAuditApplicationDefaultPagination(t *testing.T) {
	svc := newAuditService()
	actor := uuid.New()
	input := app.RecordAuditEntryInput{
		ActorID:    &actor,
		ModuleKey:  applicationModule,
		Action:     applicationAction,
		OccurredAt: time.Now(),
	}
	for range 21 {
		input.EventID = uuid.New().String()
		_, err := svc.RecordAuditEntry(t.Context(), input)
		require.NoError(t, err)
	}

	entries, err := svc.ListAuditEntries(t.Context(), domain.AuditFilter{ActorID: &actor})

	require.NoError(t, err)
	require.Len(t, entries, 20)
	lastPage, err := svc.ListAuditEntries(t.Context(), domain.AuditFilter{
		ActorID: &actor,
		Limit:   20,
		Offset:  20,
	})
	require.NoError(t, err)
	require.Len(t, lastPage, 1)
}
