package http

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/distributed-programming-2026/lib/requestid"
	"github.com/stretchr/testify/require"
)

func TestRequestIDMiddleware(t *testing.T) {
	id := requestid.New()
	for _, values := range [][]string{{id}, {"invalid"}, {id, id}, nil} {
		r := httptest.NewRequest(http.MethodGet, "/api/test", http.NoBody)
		r.Header[http.CanonicalHeaderKey(requestid.Header)] = values
		w := httptest.NewRecorder()
		handler := withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.True(t, requestid.Valid(requestid.ID(r.Context())))
			require.Equal(t, requestid.ID(r.Context()), w.Header().Get(requestid.Header))
			w.WriteHeader(http.StatusBadRequest)
		}))
		handler.ServeHTTP(w, r)
		require.Equal(t, http.StatusBadRequest, w.Code)
		if len(values) == 1 && values[0] == id {
			require.Equal(t, id, w.Header().Get(requestid.Header))
		} else {
			require.NotEqual(t, id, w.Header().Get(requestid.Header))
		}
	}
}
