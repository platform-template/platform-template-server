package healthcheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckHTTP(t *testing.T) {
	for _, test := range []struct {
		name    string
		status  int
		wantErr bool
	}{
		{name: "ready", status: http.StatusNoContent},
		{name: "unexpected success", status: http.StatusOK, wantErr: true},
		{name: "unavailable", status: http.StatusServiceUnavailable, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/healthz" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.WriteHeader(test.status)
			}))
			defer server.Close()

			err := CheckHTTP(context.Background(), server.URL+"/healthz")

			if (err != nil) != test.wantErr {
				t.Fatalf("CheckHTTP() = %v, want error: %t", err, test.wantErr)
			}
		})
	}
}

func TestCheckHTTPRejectsRedirect(t *testing.T) {
	var redirected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	err := CheckHTTP(context.Background(), server.URL)

	if err == nil || redirected.Load() {
		t.Fatal("redirect must be rejected without requesting its destination")
	}
}

func TestCheckHTTPRespectsContextDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := CheckHTTP(ctx, server.URL)

	if err == nil || ctx.Err() == nil {
		t.Fatal("expected the request to fail when its deadline expires")
	}
}
