package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/distributed-programming-2026/lib/requestid"
	"github.com/stretchr/testify/require"
)

func TestRequestIDMiddleware(t *testing.T) {
	for _, id := range []string{"client-42", requestid.New(), "550e8400-e29b-41d4-a716-446655440000"} {
		t.Run(id, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/test", http.NoBody)
			r.Header.Set(requestid.Header, id)
			w := httptest.NewRecorder()
			handler := withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, id, requestid.ID(r.Context()))
				w.WriteHeader(http.StatusBadRequest)
			}))
			handler.ServeHTTP(w, r)
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.Equal(t, id, w.Header().Get(requestid.Header))
		})
	}
}

func TestRequestIDMiddlewareReplacesInvalidIDs(t *testing.T) {
	for _, values := range [][]string{nil, {""}, {"bad\tvalue"}, {"one", "two"}, {strings.Repeat("a", 256)}} {
		r := httptest.NewRequest(http.MethodGet, "/api/test", http.NoBody)
		r.Header[http.CanonicalHeaderKey(requestid.Header)] = values
		w := httptest.NewRecorder()
		handler := withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := requestid.ID(r.Context())
			require.True(t, requestid.Valid(id))
			require.Equal(t, id, w.Header().Get(requestid.Header))
			require.NotContains(t, values, id)
			w.WriteHeader(http.StatusBadRequest)
		}))
		handler.ServeHTTP(w, r)
		require.Equal(t, http.StatusBadRequest, w.Code)
	}
}
