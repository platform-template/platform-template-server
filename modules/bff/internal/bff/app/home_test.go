package app

import (
	"context"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

type homeProfile struct{ id uuid.UUID }

func (p homeProfile) Get(context.Context, uuid.UUID) (Profile, error) {
	return Profile{UserID: p.id}, nil
}

type homeReader struct {
	calls chan string
	err   error
}

func (r homeReader) Resources(_ context.Context, token, module string) ([]HomeResource, error) {
	r.calls <- token + ":" + module
	return []HomeResource{{Module: module, ID: "id", Name: "name", Role: "owner"}}, r.err
}
func (r homeReader) UnreadCount(_ context.Context, token string) (int64, error) {
	r.calls <- token + ":notifications"
	return 3, r.err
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

func TestHomeFailsClosed(t *testing.T) {
	user := uuid.New()
	svc := NewBootstrapService(&fakeSessions{user: user}, &fakeAccess{modules: []string{shoppingModule}})
	svc.SetProfileReader(homeProfile{id: user})
	calls := make(chan string, 6)
	svc.SetHomeReader(homeReader{calls: calls, err: ErrUnavailable})

	home, err := svc.GetHome(t.Context(), "")
	require.ErrorIs(t, err, ErrUnauthenticated)
	require.Empty(t, calls)
	require.Zero(t, home)

	home, err = svc.GetHome(t.Context(), "token")
	require.ErrorIs(t, err, ErrUnavailable)
	require.Zero(t, home)
}
