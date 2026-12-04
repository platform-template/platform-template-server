//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"e2e/internal/clients"
	"e2e/internal/fixtures"
	identityhttp "identity/api/server/publicapi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func profile(t *testing.T, ctx context.Context, cookie *http.Cookie) *identityhttp.GetCurrentIdentityResponse {
	t.Helper()
	address, err := env.GatewayAddress(ctx)
	require.NoError(t, err)
	client, err := identityhttp.NewClientWithResponses(address)
	require.NoError(t, err)
	response, err := client.GetCurrentIdentityWithResponse(ctx, func(_ context.Context, request *http.Request) error {
		request.AddCookie(cookie)
		return nil
	})
	require.NoError(t, err)
	return response
}

func TestRegisterUser(t *testing.T) {
	ctx, client, user := scenario(t)
	registration, err := clients.Registration(ctx, env)
	require.NoError(t, err)
	response, err := registration.RegisterWithResponse(ctx, user)
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, response.StatusCode())
	require.NotNil(t, response.JSON201)
	cookie := loggedIn(t, ctx, client, user.Login, user.Password)
	result := profile(t, ctx, cookie)
	require.Equal(t, http.StatusOK, result.StatusCode())
	require.NotNil(t, result.JSON200)
	require.Equal(t, response.JSON201.UserId.String(), result.JSON200.UserId.String())
	require.Equal(t, user.Login, result.JSON200.Login)
	require.Equal(t, user.FirstName, result.JSON200.FirstName)
	require.Equal(t, user.LastName, result.JSON200.LastName)
	require.Equal(t, user.MiddleName, result.JSON200.MiddleName)
	require.Equal(t, user.Email, result.JSON200.Email)
}

func TestRegisterDuplicateLogin(t *testing.T) {
	ctx, client, user := scenario(t)
	id := registeredUser(t, ctx, user)
	originalCookie := loggedIn(t, ctx, client, user.Login, user.Password)
	originalProfile := profile(t, ctx, originalCookie)
	require.Equal(t, http.StatusOK, originalProfile.StatusCode())
	require.NotNil(t, originalProfile.JSON200)
	duplicate := user
	duplicate.Email = "duplicate-" + user.Email
	duplicate.Password = "other-password-123"
	duplicate.FirstName = "Other"
	registration, err := clients.Registration(ctx, env)
	require.NoError(t, err)
	response, err := registration.RegisterWithResponse(ctx, duplicate)
	require.NoError(t, err)
	require.Equal(t, http.StatusConflict, response.StatusCode())
	cookie := loggedIn(t, ctx, client, user.Login, user.Password)
	wrong, err := client.LoginWithResponse(ctx, authLogin(user.Login, duplicate.Password))
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, wrong.StatusCode())
	result := profile(t, ctx, cookie)
	require.Equal(t, http.StatusOK, result.StatusCode())
	require.NotNil(t, result.JSON200)
	require.Equal(t, originalProfile.JSON200, result.JSON200)
	require.Equal(t, id, result.JSON200.UserId.String())
	require.Equal(t, user.FirstName, result.JSON200.FirstName)
	require.Equal(t, user.Email, result.JSON200.Email)
}

func TestRegistrationServiceIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	auth, err := clients.Auth(ctx, env)
	require.NoError(t, err)
	registration, err := clients.Registration(ctx, env)
	require.NoError(t, err)
	user, err := fixtures.User()
	require.NoError(t, err)
	id := registeredUser(t, ctx, user)
	newUser, err := fixtures.User()
	require.NoError(t, err)

	const service = "registration-service"
	require.NoError(t, env.StopService(ctx, service))
	restarted := false
	t.Cleanup(func() {
		if !restarted {
			recoveryCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			require.NoError(t, env.StartService(recoveryCtx, service))
		}
	})

	// Login and profile do not depend on the registration coordinator.
	cookie := loggedIn(t, ctx, auth, user.Login, user.Password)
	identity := profile(t, ctx, cookie)
	require.Equal(t, http.StatusOK, identity.StatusCode())
	require.Equal(t, id, identity.JSON200.UserId.String())

	response, err := registration.RegisterWithResponse(ctx, newUser)
	require.NoError(t, err)
	require.GreaterOrEqual(t, response.StatusCode(), http.StatusInternalServerError)
	absent, err := auth.LoginWithResponse(ctx, authLogin(newUser.Login, newUser.Password))
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, absent.StatusCode())

	require.NoError(t, env.StartService(ctx, service))
	restarted = true
	invalid := newUser
	invalid.Password = "short"
	require.Eventually(t, func() bool {
		result, err := registration.RegisterWithResponse(ctx, invalid)
		return err == nil && result.StatusCode() == http.StatusBadRequest
	}, 25*time.Second, 250*time.Millisecond)
	newID := registeredUser(t, ctx, newUser)
	newCookie := loggedIn(t, ctx, auth, newUser.Login, newUser.Password)
	newProfile := profile(t, ctx, newCookie)
	require.Equal(t, http.StatusOK, newProfile.StatusCode())
	require.Equal(t, newID, newProfile.JSON200.UserId.String())
}

func TestRegistrationAudit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	admin := adminUser(ctx, t)
	registration, err := clients.Registration(ctx, env)
	require.NoError(t, err)
	user, err := fixtures.User()
	require.NoError(t, err)

	response, err := registration.RegisterWithResponse(ctx, user)
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, response.StatusCode())
	require.NotNil(t, response.JSON201)
	userID := response.JSON201.UserId.String()
	requestID := response.HTTPResponse.Header.Get("X-Request-ID")
	require.NotEmpty(t, requestID)

	duplicate, err := registration.RegisterWithResponse(ctx, user)
	require.NoError(t, err)
	require.Equal(t, http.StatusConflict, duplicate.StatusCode())

	c := newSystemHTTP(ctx, t)
	query := url.Values{"targetId": {userID}, "action": {"user.registered"}}
	c.waitJSON(ctx, t, admin, auditPath+"?"+query.Encode(), func(collected *assert.CollectT, data []byte) {
		result := decodeJSON[struct {
			Entries []struct {
				EventID   string
				ActorID   string
				ModuleKey string
				Action    string
				TargetID  string
				RequestID string
			}
		}](collected, data)
		require.Len(collected, result.Entries, 1)
		entry := result.Entries[0]
		require.NotEmpty(collected, entry.EventID)
		require.Equal(collected, userID, entry.ActorID)
		require.Equal(collected, "registration", entry.ModuleKey)
		require.Equal(collected, "user.registered", entry.Action)
		require.Equal(collected, userID, entry.TargetID)
		require.Equal(collected, requestID, entry.RequestID)
	})
}
