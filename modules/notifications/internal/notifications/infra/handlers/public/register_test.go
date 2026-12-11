package public

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

func TestGatewayIdentity(t *testing.T) {
	user := uuid.New()
	const attackerOrigin = "https://attacker.test"
	const sameOrigin = "http://example.test"
	for _, tc := range []struct {
		name, method     string
		identity, origin []string
		body             string
		status           int
	}{
		{
			name:     "valid",
			method:   http.MethodGet,
			identity: []string{user.String()},
			status:   204,
		},
		{
			name:   "missing",
			method: http.MethodGet,
			status: 401,
		},
		{
			name:     "invalid",
			method:   http.MethodGet,
			identity: []string{"invalid"},
			status:   401,
		},
		{
			name:     "nil",
			method:   http.MethodGet,
			identity: []string{uuid.Nil().String()},
			status:   401,
		},
		{
			name:     "duplicate",
			method:   http.MethodGet,
			identity: []string{user.String(), user.String()},
			status:   401,
		},
		{
			name:     "cross origin",
			method:   http.MethodPatch,
			identity: []string{user.String()},
			origin:   []string{attackerOrigin},
			status:   403,
		},
		{
			name:     "duplicate origin",
			method:   http.MethodPatch,
			identity: []string{user.String()},
			origin:   []string{sameOrigin, attackerOrigin},
			status:   403,
		},
		{
			name:     "patch body",
			method:   http.MethodPatch,
			identity: []string{user.String()},
			body:     "{}",
			status:   400,
		},
		{
			name:     "valid patch",
			method:   http.MethodPatch,
			identity: []string{user.String()},
			origin:   []string{sameOrigin},
			status:   204,
		},
		{
			name:     "cross origin delete",
			method:   http.MethodDelete,
			identity: []string{user.String()},
			origin:   []string{attackerOrigin},
			status:   403,
		},
		{
			name:     "delete body",
			method:   http.MethodDelete,
			identity: []string{user.String()},
			body:     "{}",
			status:   400,
		},
		{
			name:     "valid delete",
			method:   http.MethodDelete,
			identity: []string{user.String()},
			origin:   []string{sameOrigin},
			status:   204,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := "http://example.test/api/public/v1/notifications"
			if tc.method == http.MethodPatch {
				path += "/id/read"
			}
			request := httptest.NewRequest(tc.method, path, strings.NewReader(tc.body))
			request.Header["X-Auth-User"] = tc.identity
			request.Header["Origin"] = tc.origin
			request.Header.Set("Cookie", "session=unverified")
			request.Header.Set("X-User-ID", uuid.New().String())
			called := false
			handler := authenticateNotifications(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				require.Equal(t, user, r.Context().Value(userIDKey{}))
				w.WriteHeader(http.StatusNoContent)
			}))
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			require.Equal(t, tc.status, response.Code)
			require.Equal(t, tc.status == http.StatusNoContent, called)
		})
	}
}
