package http

import (
	"net/http"

	"github.com/distributed-programming-2026/lib/requestid"
)

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := singleValue(r.Header, requestid.Header)
		if !requestid.Valid(id) {
			id = requestid.New()
		}
		// Only the private Gateway-to-service transport can supply this token.
		ctx := requestid.WithToken(r.Context(), id, singleValue(r.Header, requestid.InternalHeader))
		w.Header().Set(requestid.Header, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func singleValue(headers http.Header, key string) string {
	values := headers.Values(key)
	if len(values) != 1 {
		return ""
	}
	return values[0]
}
