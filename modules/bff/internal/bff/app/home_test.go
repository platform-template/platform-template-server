package app

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

const arbitraryModule = "arbitrary-module"

type homeProfile struct {
	profile   Profile
	requested uuid.UUID
	err       error
}

func (p *homeProfile) Get(_ context.Context, id uuid.UUID) (Profile, error) {
	p.requested = id
	return p.profile, p.err
}

type fakeNotifications struct {
	count int64
	err   error
	token string
}

func (f *fakeNotifications) UnreadCount(_ context.Context, token string) (int64, error) {
	f.token = token
	return f.count, f.err
}

func TestHomeAggregatesCoreData(t *testing.T) {
	user := uuid.New()
	sessions := &fakeSessions{
		user: user,
	}
	access := &fakeAccess{
		modules: []string{arbitraryModule, inventoryModule},
	}
	profiles := &homeProfile{
		profile: Profile{
			UserID:    user,
			FirstName: "Ada",
		},
	}
	svc := NewBootstrapService(sessions, access)
	svc.SetProfileReader(profiles)
	notifications := &fakeNotifications{
		count: 3,
	}
	svc.SetNotificationReader(notifications)

	home, err := svc.GetHome(t.Context(), "token")

	require.NoError(t, err)
	require.Equal(t, user, profiles.requested)
	require.Equal(t, user, access.user)
	require.Equal(t, "token", access.token)
	require.Equal(t, "token", sessions.token)
	require.Equal(t, "token", notifications.token)
	require.Equal(t, Home{
		Bootstrap: Bootstrap{
			UserID:        user,
			Authenticated: true,
			Modules:       []string{arbitraryModule, inventoryModule},
		},
		Profile:             profiles.profile,
		UnreadCount:         3,
		UnavailableSections: []string{},
	}, home)
}

func TestHomeRejectsMissingSession(t *testing.T) {
	profiles := &homeProfile{}
	svc := NewBootstrapService(&fakeSessions{}, &fakeAccess{})
	svc.SetProfileReader(profiles)

	home, err := svc.GetHome(t.Context(), "")

	require.ErrorIs(t, err, ErrUnauthenticated)
	require.Zero(t, profiles.requested)
	require.Zero(t, home)
}

func TestHomeRejectsAccessFailure(t *testing.T) {
	offline := errors.New("offline")
	svc := NewBootstrapService(
		&fakeSessions{
			user: uuid.New(),
		},
		&fakeAccess{
			err: offline,
		},
	)
	profiles := &homeProfile{}
	svc.SetProfileReader(profiles)

	home, err := svc.GetHome(t.Context(), "token")

	require.ErrorIs(t, err, offline)
	require.Zero(t, profiles.requested)
	require.Zero(t, home)
}

func TestHomeRejectsUnavailableProfile(t *testing.T) {
	svc := NewBootstrapService(
		&fakeSessions{
			user: uuid.New(),
		},
		&fakeAccess{},
	)
	svc.SetProfileReader(&homeProfile{
		err: ErrUnavailable,
	})

	home, err := svc.GetHome(t.Context(), "token")

	require.ErrorIs(t, err, ErrUnavailable)
	require.Zero(t, home)
}

func TestHomeRejectsMismatchedProfile(t *testing.T) {
	svc := NewBootstrapService(
		&fakeSessions{
			user: uuid.New(),
		},
		&fakeAccess{},
	)
	svc.SetProfileReader(&homeProfile{
		profile: Profile{
			UserID: uuid.New(),
		},
	})

	home, err := svc.GetHome(t.Context(), "token")

	require.ErrorIs(t, err, ErrUnavailable)
	require.Zero(t, home)
}

func TestHomeRejectsCancelledRequest(t *testing.T) {
	user := uuid.New()
	svc := NewBootstrapService(
		&fakeSessions{
			user: user,
		},
		&fakeAccess{},
	)
	svc.SetProfileReader(&homeProfile{
		profile: Profile{
			UserID: user,
		},
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	home, err := svc.GetHome(ctx, "token")

	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, home)
}

func TestHomeMarksNotificationsUnavailable(t *testing.T) {
	user := uuid.New()
	svc := NewBootstrapService(
		&fakeSessions{
			user: user,
		},
		&fakeAccess{},
	)
	svc.SetProfileReader(&homeProfile{
		profile: Profile{
			UserID: user,
		},
	})
	svc.SetNotificationReader(&fakeNotifications{
		err: ErrUnavailable,
	})

	home, err := svc.GetHome(t.Context(), "token")

	require.NoError(t, err)
	require.Equal(t, user, home.Profile.UserID)
	require.Equal(t, []string{"notifications"}, home.UnavailableSections)
	require.Zero(t, home.UnreadCount)
}

func TestHomeRejectsExpiredSessionDuringNotificationRead(t *testing.T) {
	user := uuid.New()
	svc := NewBootstrapService(
		&fakeSessions{
			user: user,
		},
		&fakeAccess{},
	)
	svc.SetProfileReader(&homeProfile{
		profile: Profile{
			UserID: user,
		},
	})
	svc.SetNotificationReader(&fakeNotifications{
		err: ErrUnauthenticated,
	})

	home, err := svc.GetHome(t.Context(), "token")

	require.ErrorIs(t, err, ErrUnauthenticated)
	require.Zero(t, home)
}
