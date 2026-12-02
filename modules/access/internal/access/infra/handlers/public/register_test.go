package public

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

func TestAccessGatewayIdentityAndOrigin(t *testing.T) {
	user := uuid.New()
	for _, tc := range []struct {
		name             string
		identity, origin []string
		status           int
	}{
		{name: "valid", identity: []string{user.String()}, status: 204},
		{name: "missing", status: 401},
		{name: "malformed", identity: []string{"invalid"}, status: 401},
		{name: "duplicate", identity: []string{user.String(), user.String()}, status: 401},
		{name: "same origin", identity: []string{user.String()}, origin: []string{"http://example.test"}, status: 204},
		{name: "foreign origin", identity: []string{user.String()}, origin: []string{"https://attacker.test"}, status: 403},
		{name: "duplicate origin", identity: []string{user.String()}, origin: []string{"http://example.test", "https://attacker.test"}, status: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(
				http.MethodGet,
				"http://example.test/api/public/v1/resources/inventory",
				http.NoBody,
			)
			request.Header["X-Auth-User"] = tc.identity
			request.Header["Origin"] = tc.origin
			called := false
			handler := authorizeAccess(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
