//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"e2e/internal/helpers"
)

func TestRegisterUser(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	c := suite.HTTP(ctx, t)
	user := helpers.NewUser(t)

	data := c.Expect(
		ctx,
		t,
		helpers.User{},
		http.MethodPost,
		helpers.RegisterPath,
		user,
		http.StatusCreated,
	)
	registered := helpers.DecodeJSON[helpers.RegisterView](t, data)
	require.NotEqual(t, uuid.Nil, registered.UserID)

	actor := helpers.User{
		Cookie: c.Login(ctx, t, user.Login, user.Password),
	}
	profile := helpers.GetJSON[helpers.ProfileView](ctx, t, c, actor, helpers.ProfilePath)
	require.Equal(
		t,
		helpers.ProfileView{
			UserID:     registered.UserID,
			Login:      user.Login,
			FirstName:  user.FirstName,
			LastName:   user.LastName,
			MiddleName: user.MiddleName,
			Email:      user.Email,
		},
		profile,
	)
}

func TestRegisterDuplicateLogin(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	c := suite.HTTP(ctx, t)
	user := helpers.NewUser(t)
	id := c.RegisterUser(ctx, t, user)
	originalActor := helpers.User{
		Cookie: c.Login(ctx, t, user.Login, user.Password),
	}
	originalProfile := helpers.GetJSON[helpers.ProfileView](
		ctx,
		t,
		c,
		originalActor,
		helpers.ProfilePath,
	)

	duplicate := user
	duplicate.Email = "duplicate-" + user.Email
	duplicate.Password = "other-password-123"
	duplicate.FirstName = "Other"

	c.Expect(
		ctx,
		t,
		helpers.User{},
		http.MethodPost,
		helpers.RegisterPath,
		duplicate,
		http.StatusConflict,
	)

	actor := helpers.User{
		Cookie: c.Login(ctx, t, user.Login, user.Password),
	}
	c.Expect(
		ctx,
		t,
		helpers.User{},
		http.MethodPost,
		helpers.LoginPath,
		map[string]string{
			"login":    user.Login,
			"password": duplicate.Password,
		},
		http.StatusUnauthorized,
	)

	profile := helpers.GetJSON[helpers.ProfileView](ctx, t, c, actor, helpers.ProfilePath)
	require.Equal(t, originalProfile, profile)
	require.Equal(t, id, profile.UserID.String())
	require.Equal(t, user.FirstName, profile.FirstName)
	require.Equal(t, user.Email, profile.Email)
}
