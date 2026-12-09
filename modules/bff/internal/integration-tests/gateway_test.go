package integration_tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bff/internal/bff/app"
	"bff/internal/bff/infra/http/gateway"

	"github.com/distributed-programming-2026/lib/requestid"

	"github.com/stretchr/testify/require"
)

func TestClientForwardsSessionToNotifications(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err != nil || cookie.Value != "valid-token" || len(r.Cookies()) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/notifications/api/public/v1/notifications/unread-count":
			_, _ = fmt.Fprint(w, `{"count":7}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, err := gateway.NewClient(server.URL)
	require.NoError(t, err)

	count, err := client.UnreadCount(t.Context(), "valid-token")
	require.NoError(t, err)
	require.EqualValues(t, 7, count)
}

func TestClientRejectsInvalidResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{
			name:   "unauthorized",
			status: http.StatusUnauthorized,
			body:   "",
			want:   app.ErrUnauthenticated,
		},
		{
			name:   "forbidden",
			status: http.StatusForbidden,
			body:   "",
			want:   app.ErrUnavailable,
		},
		{
			name:   "unavailable",
			status: http.StatusServiceUnavailable,
			body:   "",
			want:   app.ErrUnavailable,
		},
		{
			name:   "missing count",
			status: http.StatusOK,
			body:   `{}`,
			want:   app.ErrUnavailable,
		},
		{
			name:   "negative count",
			status: http.StatusOK,
			body:   `{"count":-1}`,
			want:   app.ErrUnavailable,
		},
		{
			name:   "trailing body",
			status: http.StatusOK,
			body:   `{"count":1}{}`,
			want:   app.ErrUnavailable,
		},
		{
			name:   "oversized trailing whitespace",
			status: http.StatusOK,
			body:   `{"count":1}` + strings.Repeat(" ", 8<<20),
			want:   app.ErrUnavailable,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client, err := gateway.NewClient(server.URL)
			require.NoError(t, err)
			_, err = client.UnreadCount(t.Context(), "token")
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestClientPreservesRequestID(t *testing.T) {
	const id = "client-42"
	for _, tc := range []struct {
		name       string
		responseID string
		status     int
		want       error
	}{
		{
			name:       "matching ID",
			responseID: id,
			status:     http.StatusOK,
		},
		{
			name:   "missing ID",
			status: http.StatusOK,
			want:   app.ErrUnavailable,
		},
		{
			name:       "different ID",
			responseID: "different",
			status:     http.StatusOK,
			want:       app.ErrUnavailable,
		},
		{
			name:   "gateway authorization error",
			status: http.StatusUnauthorized,
			want:   app.ErrUnauthenticated,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, id, r.Header.Get(requestid.Header))
				if tc.responseID != "" {
					w.Header().Set(requestid.Header, tc.responseID)
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, `{"count":7}`)
			}))
			defer server.Close()
			client, err := gateway.NewClient(server.URL)
			require.NoError(t, err)
			count, err := client.UnreadCount(requestid.With(t.Context(), id), "token")
			if tc.want == nil {
				require.NoError(t, err)
				require.EqualValues(t, 7, count)
			} else {
				require.ErrorIs(t, err, tc.want)
			}
		})
	}
}
