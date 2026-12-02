package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"bff/internal/bff/app"

	"github.com/distributed-programming-2026/lib/requestid"

	"github.com/stretchr/testify/require"
)

func TestClientForwardsSessionAndUsesPublicRoutes(t *testing.T) {
	id := uuid.New().String()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err != nil || cookie.Value != "valid-token" || len(r.Cookies()) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/recipes/api/public/v1/recipes":
			if r.URL.Query().Get("limit") != "20" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = fmt.Fprintf(w, `{"recipes":[{"id":%q,"name":"Soup","role":"viewer","ingredients":[]}]}`, id)
		case "/notifications/api/public/v1/notifications/unread-count":
			_, _ = fmt.Fprint(w, `{"count":7}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, err := NewClient(server.URL)
	require.NoError(t, err)

	resources, err := client.Resources(t.Context(), "valid-token", "recipes")
	require.NoError(t, err)
	require.Equal(t, []app.HomeResource{{Module: "recipes", ID: id, Name: "Soup", Role: "viewer"}}, resources)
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
		{"unauthorized", 401, "", app.ErrUnauthenticated},
		{"forbidden", 403, "", app.ErrUnavailable},
		{"unavailable", 503, "", app.ErrUnavailable},
		{"missing count", 200, `{}`, app.ErrUnavailable},
		{"negative count", 200, `{"count":-1}`, app.ErrUnavailable},
		{"trailing body", 200, `{"count":1}{}`, app.ErrUnavailable},
		{"oversized trailing whitespace", 200, `{"count":1}` + strings.Repeat(" ", maxResponseBytes), app.ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client, err := NewClient(server.URL)
			require.NoError(t, err)
			_, err = client.UnreadCount(t.Context(), "token")
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestClientRejectsInvalidResourceRoles(t *testing.T) {
	id := uuid.New().String()
	for _, tc := range []struct {
		name string
		body string
	}{
		{"missing role", fmt.Sprintf(`{"inventories":[{"id":%q,"name":"Fridge"}]}`, id)},
		{"unknown role", fmt.Sprintf(`{"inventories":[{"id":%q,"name":"Fridge","role":"admin"}]}`, id)},
		{"duplicate resource", fmt.Sprintf(`{"inventories":[
			{"id":%q,"name":"Fridge","role":"owner"},{"id":%q,"name":"Fridge","role":"viewer"}]}`, id, id)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client, err := NewClient(server.URL)
			require.NoError(t, err)

			resources, err := client.Resources(t.Context(), "token", "inventory")

			require.ErrorIs(t, err, app.ErrUnavailable)
			require.Nil(t, resources)
		})
	}
}

func TestClientPreservesRequestContext(t *testing.T) {
	id := requestid.New()
	for _, valid := range []bool{true, false} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "signed-context", r.Header.Get(requestid.ForwardHeader))
			require.Empty(t, r.Header.Get(requestid.Header))
			if valid {
				w.Header().Set(requestid.Header, id)
			}
			_, _ = fmt.Fprint(w, `{"count":7}`)
		}))
		client, err := NewClient(server.URL)
		require.NoError(t, err)
		count, err := client.UnreadCount(requestid.WithToken(t.Context(), id, "signed-context"), "token")
		server.Close()
		if valid {
			require.NoError(t, err)
			require.EqualValues(t, 7, count)
		} else {
			require.ErrorIs(t, err, app.ErrUnavailable)
		}
	}
}
