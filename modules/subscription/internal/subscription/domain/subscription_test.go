package domain

import (
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"
)

func TestSubscriptionTransitions(t *testing.T) {
	key := Key{UserID: uuid.New(), ID: uuid.New()}
	s, err := NewSubscription(key, "run", PlanModules())
	require.NoError(t, err)
	require.Equal(t, PendingPayment, s.Status)
	_, err = s.Transition(Active, time.Time{})
	require.ErrorIs(t, err, ErrInvalidTransition)
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)
	changed, err := s.Transition(Activating, expires)
	require.NoError(t, err)
	require.True(t, changed)
	changed, err = s.Transition(Activating, expires)
	require.NoError(t, err)
	require.False(t, changed)
	_, err = s.Transition(Activating, expires.Add(time.Hour))
	require.ErrorIs(t, err, ErrInvalidTransition)
	_, err = s.Transition(Active, time.Time{})
	require.NoError(t, err)
	require.Equal(t, expires, s.ExpiresAt)
	_, err = s.Transition(Expired, time.Time{})
	require.NoError(t, err)
	_, err = s.Transition(Active, expires)
	require.ErrorIs(t, err, ErrInvalidTransition)
}
