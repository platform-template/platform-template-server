package app

import (
	"context"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

const notificationsSection = "notifications"

type homeProfile struct{ id uuid.UUID }

func (p homeProfile) Get(context.Context, uuid.UUID) (Profile, error) {
	return Profile{UserID: p.id}, nil
}

type homeReader struct {
	calls         chan string
	err           error
	failingModule string
}

func (r homeReader) Resources(_ context.Context, token, module string) ([]HomeResource, error) {
	r.calls <- token + ":" + module
	if r.failingModule == module {
		return nil, r.err
	}
	return []HomeResource{{Module: module, ID: "id", Name: "name", Role: "owner"}}, nil
}
func (r homeReader) UnreadCount(_ context.Context, token string) (int64, error) {
	r.calls <- token + ":notifications"
	if r.failingModule == notificationsSection {
		return 0, r.err
	}
	return 3, nil
}

func TestHomeUsesOnlyGrantedModules(t *testing.T) {
	user := uuid.New()
	svc := NewBootstrapService(&fakeSessions{user: user}, &fakeAccess{modules: []string{shoppingModule, "access"}})
	svc.SetProfileReader(homeProfile{id: user})
	calls := make(chan string, 6)
	svc.SetHomeReader(homeReader{calls: calls})

	home, err := svc.GetHome(t.Context(), "token")

	require.NoError(t, err)
	require.Equal(t, user, home.Profile.UserID)
	require.Len(t, home.Navigation, 1)
	require.Len(t, home.Resources, 1)
	require.Equal(t, shoppingModule, home.Resources[0].Module)
	require.EqualValues(t, 3, home.UnreadCount)
	close(calls)
	var actual []string
	for call := range calls {
		actual = append(actual, call)
	}
	require.ElementsMatch(t, []string{"token:shopping", "token:notifications"}, actual)
}

func TestHomeRejectsMissingSession(t *testing.T) {
	user := uuid.New()
	svc := NewBootstrapService(&fakeSessions{user: user}, &fakeAccess{modules: []string{shoppingModule}})
	svc.SetProfileReader(homeProfile{id: user})
	calls := make(chan string, 6)
	svc.SetHomeReader(homeReader{calls: calls})

	home, err := svc.GetHome(t.Context(), "")
	require.ErrorIs(t, err, ErrUnauthenticated)
	require.Empty(t, calls)
	require.Zero(t, home)
}

func TestHomeReturnsAvailableSectionsWhenModuleFails(t *testing.T) {
	user := uuid.New()
	svc := NewBootstrapService(
		&fakeSessions{user: user},
		&fakeAccess{modules: []string{inventoryModule, shoppingModule}},
	)
	svc.SetProfileReader(homeProfile{id: user})
	svc.SetHomeReader(homeReader{calls: make(chan string, 3), failingModule: inventoryModule, err: ErrUnavailable})

	home, err := svc.GetHome(t.Context(), "token")

	require.NoError(t, err)
	require.Equal(t, user, home.Profile.UserID)
	require.Equal(t, []string{inventoryModule}, home.UnavailableSections)
	require.Len(t, home.Resources, 1)
	require.Equal(t, shoppingModule, home.Resources[0].Module)
}

func TestHomeRejectsExpiredSessionDuringAggregation(t *testing.T) {
	user := uuid.New()
	svc := NewBootstrapService(&fakeSessions{user: user}, &fakeAccess{modules: []string{shoppingModule}})
	svc.SetProfileReader(homeProfile{id: user})
	svc.SetHomeReader(homeReader{calls: make(chan string, 3), failingModule: shoppingModule, err: ErrUnauthenticated})

	home, err := svc.GetHome(t.Context(), "token")

	require.ErrorIs(t, err, ErrUnauthenticated)
	require.Zero(t, home)
}

func TestHomeMarksUnreadCountUnavailable(t *testing.T) {
	user := uuid.New()
	svc := NewBootstrapService(&fakeSessions{user: user}, &fakeAccess{modules: []string{shoppingModule}})
	svc.SetProfileReader(homeProfile{id: user})
	svc.SetHomeReader(homeReader{calls: make(chan string, 3), failingModule: notificationsSection, err: ErrUnavailable})

	home, err := svc.GetHome(t.Context(), "token")

	require.NoError(t, err)
	require.Equal(t, []string{notificationsSection}, home.UnavailableSections)
	require.Len(t, home.Resources, 1)
}

func TestHomeRejectsCancelledRequest(t *testing.T) {
	user := uuid.New()
	svc := NewBootstrapService(&fakeSessions{user: user}, &fakeAccess{modules: []string{shoppingModule}})
	svc.SetProfileReader(homeProfile{id: user})
	svc.SetHomeReader(homeReader{calls: make(chan string, 3), failingModule: shoppingModule, err: ErrUnavailable})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	home, err := svc.GetHome(ctx, "token")

	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, home)
}
