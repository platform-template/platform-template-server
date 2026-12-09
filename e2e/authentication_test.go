//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"e2e/internal/helpers"
)

func TestLoginCreatesSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	c := suite.HTTP(ctx, t)
	user := helpers.NewUser(t)
	id := c.RegisterUser(ctx, t, user)

	response, err := c.Call(
		ctx,
		helpers.User{},
		http.MethodPost,
		helpers.LoginPath,
		map[string]string{
			"login":    user.Login,
			"password": user.Password,
		},
	)
	require.NoError(t, err)
	actor := helpers.User{
		Cookie: helpers.LoginCookie(t, response),
	}

	profile := helpers.GetJSON[helpers.ProfileView](ctx, t, c, actor, helpers.ProfilePath)
	require.Equal(t, id, profile.UserID.String())
}

func TestLoginRejectsInvalidCredentials(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	c := suite.HTTP(ctx, t)
	user := helpers.NewUser(t)
	c.RegisterUser(ctx, t, user)

	for _, tc := range []struct {
		name     string
		login    string
		password string
	}{
		{
			name:     "unknown login",
			login:    user.Login + "-absent",
			password: user.Password,
		},
		{
			name:     "wrong password",
			login:    user.Login,
			password: "wrong-password",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response, err := c.Call(
				ctx,
				helpers.User{},
				http.MethodPost,
				helpers.LoginPath,
				map[string]string{
					"login":    tc.login,
					"password": tc.password,
				},
			)
			require.NoError(t, err)
			require.Equal(t, http.StatusUnauthorized, response.StatusCode)
			require.Empty(t, response.Cookies)
		})
	}

	actor := helpers.User{
		Cookie: c.Login(ctx, t, user.Login, user.Password),
	}
	c.Expect(ctx, t, actor, http.MethodGet, helpers.ProfilePath, nil, http.StatusOK)
}

func TestLogoutRevokesSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	c := suite.HTTP(ctx, t)
	user := helpers.NewUser(t)
	c.RegisterUser(ctx, t, user)
	actor := helpers.User{
		Cookie: c.Login(ctx, t, user.Login, user.Password),
	}
	c.Expect(ctx, t, actor, http.MethodGet, helpers.ProfilePath, nil, http.StatusOK)

	c.Expect(ctx, t, actor, http.MethodPost, helpers.LogoutPath, nil, http.StatusNoContent)

	c.Expect(ctx, t, actor, http.MethodGet, helpers.ProfilePath, nil, http.StatusUnauthorized)
}

func TestChangePassword(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	c := suite.HTTP(ctx, t)
	user := helpers.NewUser(t)
	id := c.RegisterUser(ctx, t, user)
	current := helpers.User{
		Cookie: c.Login(ctx, t, user.Login, user.Password),
	}
	other := helpers.User{
		Cookie: c.Login(ctx, t, user.Login, user.Password),
	}
	const newPassword = "test-password-2"

	c.Expect(
		ctx,
		t,
		current,
		http.MethodPost,
		helpers.ChangePasswordPath,
		map[string]string{
			"oldPassword": user.Password,
			"newPassword": newPassword,
		},
		http.StatusNoContent,
	)

	currentProfile := helpers.GetJSON[helpers.ProfileView](ctx, t, c, current, helpers.ProfilePath)
	require.Equal(t, id, currentProfile.UserID.String())
	c.Expect(ctx, t, other, http.MethodGet, helpers.ProfilePath, nil, http.StatusUnauthorized)

	c.Expect(
		ctx,
		t,
		helpers.User{},
		http.MethodPost,
		helpers.LoginPath,
		map[string]string{
			"login":    user.Login,
			"password": user.Password,
		},
		http.StatusUnauthorized,
	)

	response, err := c.Call(
		ctx,
		helpers.User{},
		http.MethodPost,
		helpers.LoginPath,
		map[string]string{
			"login":    user.Login,
			"password": newPassword,
		},
	)
	require.NoError(t, err)
	newActor := helpers.User{
		Cookie: helpers.LoginCookie(t, response),
	}
	newProfile := helpers.GetJSON[helpers.ProfileView](ctx, t, c, newActor, helpers.ProfilePath)
	require.Equal(t, id, newProfile.UserID.String())
}

func TestIncorrectCurrentPasswordPreservesSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	c := suite.HTTP(ctx, t)
	user := helpers.NewUser(t)
	id := c.RegisterUser(ctx, t, user)
	actor := helpers.User{
		Cookie: c.Login(ctx, t, user.Login, user.Password),
	}

	c.Expect(
		ctx,
		t,
		actor,
		http.MethodPost,
		helpers.ChangePasswordPath,
		map[string]string{
			"oldPassword": "wrong-password",
			"newPassword": "new-password-123",
		},
		http.StatusUnprocessableEntity,
	)

	profile := helpers.GetJSON[helpers.ProfileView](ctx, t, c, actor, helpers.ProfilePath)
	require.Equal(t, id, profile.UserID.String())
}
