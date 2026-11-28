package http

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

func TestGatewayUser(t *testing.T) {
	user := uuid.New()
	for _, tc := range []struct {
		name   string
		values []string
		origin []string
		status int
	}{
		{"valid", []string{user.String()}, nil, 0},
		{"same origin", []string{user.String()}, []string{"http://example.com"}, 0},
		{"missing", nil, nil, 401},
		{"malformed", []string{"not-uuid"}, nil, 401},
		{"nil uuid", []string{uuid.Nil().String()}, nil, 401},
		{"duplicate", []string{user.String(), user.String()}, nil, 401},
		{"cross origin", []string{user.String()}, []string{"https://example.org"}, 403},
		{"duplicate origin", []string{user.String()}, []string{"http://example.com", "https://example.org"}, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://example.com/api", http.NoBody)
			request.Header["X-Auth-User"] = tc.values
			request.Header["Origin"] = tc.origin

			actual, status := GatewayUser(request)

			require.Equal(t, tc.status, status)
			if tc.status == 0 {
				require.Equal(t, user, actual)
			} else {
				require.Equal(t, uuid.Nil(), actual)
			}
		})
	}
}
