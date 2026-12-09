package integration_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"bff/internal/bff/app"
	"bff/internal/bff/infra/handlers/public"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

const validToken = "valid"

type homeCore struct {
	userID          uuid.UUID
	profileErr      error
	notificationErr error
}

func (c homeCore) Resolve(_ context.Context, token string) (uuid.UUID, error) {
	if token != validToken {
		return uuid.Nil(), app.ErrUnauthenticated
	}
	return c.userID, nil
}

func (c homeCore) List(
	_ context.Context,
	token string,
	userID uuid.UUID,
) (modules []string, superuser bool, err error) {
	if token != validToken || userID != c.userID {
		return nil, false, app.ErrUnauthenticated
	}
	return []string{"inventory"}, false, nil
}

func (c homeCore) Get(_ context.Context, userID uuid.UUID) (app.Profile, error) {
	if c.profileErr != nil {
		return app.Profile{}, c.profileErr
	}
	return app.Profile{
		UserID:    userID,
		FirstName: "Ada",
		LastName:  "Lovelace",
		Login:     "ada",
		Email:     "ada@example.com",
	}, nil
}

func (c homeCore) UnreadCount(_ context.Context, token string) (int64, error) {
	if token != validToken {
		return 0, app.ErrUnauthenticated
	}
	if c.notificationErr != nil {
		return 0, c.notificationErr
	}
	return 7, nil
}

func newHomeRouter(t *testing.T, core homeCore) http.Handler {
	t.Helper()
	svc := app.NewBootstrapService(core, core)
	svc.SetProfileReader(core)
	svc.SetNotificationReader(core)
	register, err := public.Register(svc, slog.Default())
	require.NoError(t, err)
	router := chi.NewRouter()
	require.NoError(t, register(router))
	return router
}

func TestHomeHTTPReturnsOnlyCoreData(t *testing.T) {
	userID := uuid.New()
	router := newHomeRouter(t, homeCore{
		userID: userID,
	})
	req := httptest.NewRequest(http.MethodGet, "/api/public/v1/home", http.NoBody)
	req.Header.Set("Cookie", "session="+validToken)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, req)

	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, fmt.Sprintf(`{
        "bootstrap": {
            "userId": "%s",
            "authenticated": true,
            "modules": ["inventory"],
            "superuser": false
        },
        "profile": {
            "userId": "%s",
            "firstName": "Ada",
            "lastName": "Lovelace",
            "middleName": "",
            "login": "ada",
            "email": "ada@example.com"
        },
        "unreadCount": 7,
        "unavailableSections": []
    }`, userID, userID), response.Body.String())
}

func TestHomeHTTPRequiresSession(t *testing.T) {
	router := newHomeRouter(t, homeCore{
		userID: uuid.New(),
	})
	for _, token := range []string{"", "invalid"} {
		req := httptest.NewRequest(http.MethodGet, "/api/public/v1/home", http.NoBody)
		if token != "" {
			req.Header.Set("Cookie", "session="+token)
		}
		response := httptest.NewRecorder()

		router.ServeHTTP(response, req)

		require.Equal(t, http.StatusUnauthorized, response.Code)
	}
}

func TestHomeHTTPReturnsUnavailableWhenCoreFails(t *testing.T) {
	router := newHomeRouter(t, homeCore{
		userID:     uuid.New(),
		profileErr: app.ErrUnavailable,
	})
	req := httptest.NewRequest(http.MethodGet, "/api/public/v1/home", http.NoBody)
	req.Header.Set("Cookie", "session="+validToken)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, req)

	require.Equal(t, http.StatusServiceUnavailable, response.Code)
}

func TestHomeHTTPReturnsPartialCoreData(t *testing.T) {
	router := newHomeRouter(t, homeCore{
		userID:          uuid.New(),
		notificationErr: app.ErrUnavailable,
	})
	req := httptest.NewRequest(http.MethodGet, "/api/public/v1/home", http.NoBody)
	req.Header.Set("Cookie", "session="+validToken)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, req)

	require.Equal(t, http.StatusOK, response.Code)
	var home map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &home))
	require.Len(t, home, 4)
	require.Equal(t, []any{"notifications"}, home["unavailableSections"])
	require.Equal(t, float64(0), home["unreadCount"])
}
