package helpers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	LoginPath          = "/api/v1/auth/login"
	LogoutPath         = "/api/v1/auth/logout"
	ChangePasswordPath = "/api/v1/auth/change-password"
	RegisterPath       = "/api/v1/auth/register"
	ProfilePath        = "/api/v1/identity/me"
)

type RegisterRequest struct {
	FirstName  string  `json:"firstName"`
	LastName   string  `json:"lastName"`
	MiddleName *string `json:"middleName,omitempty"`
	Login      string  `json:"login"`
	Email      string  `json:"email"`
	Password   string  `json:"password"`
}

type RegisterView struct {
	UserID uuid.UUID `json:"userId"`
}

type ProfileView struct {
	UserID     uuid.UUID `json:"userId"`
	FirstName  string    `json:"firstName"`
	LastName   string    `json:"lastName"`
	MiddleName *string   `json:"middleName"`
	Login      string    `json:"login"`
	Email      string    `json:"email"`
}

type User struct {
	ID     string
	Cookie *http.Cookie
}

func (c HTTP) RegisterUser(ctx context.Context, t *testing.T, user RegisterRequest) string {
	t.Helper()
	data := c.Expect(ctx, t, User{}, http.MethodPost, RegisterPath, user, http.StatusCreated)
	registered := DecodeJSON[RegisterView](t, data)
	require.NotEqual(t, uuid.Nil, registered.UserID)
	return registered.UserID.String()
}

func (c HTTP) Login(
	ctx context.Context,
	t *testing.T,
	login string,
	password string,
) *http.Cookie {
	t.Helper()
	response, err := c.Call(
		ctx,
		User{},
		http.MethodPost,
		LoginPath,
		map[string]string{
			"login":    login,
			"password": password,
		},
	)
	require.NoError(t, err)
	return LoginCookie(t, response)
}

func LoginCookie(t *testing.T, response Response) *http.Cookie {
	t.Helper()
	require.Equal(t, http.StatusNoContent, response.StatusCode, "%s", response.Body)
	require.Len(t, response.Cookies, 1)
	cookie := response.Cookies[0]
	require.Equal(t, "session", cookie.Name)
	require.True(t, cookie.HttpOnly)
	require.NotEmpty(t, cookie.Value)
	return cookie
}

func NewUser(t *testing.T) RegisterRequest {
	t.Helper()
	var id [12]byte
	_, err := rand.Read(id[:])
	require.NoError(t, err)
	suffix := hex.EncodeToString(id[:])
	middle := "E2E"
	return RegisterRequest{
		FirstName:  "Ada",
		LastName:   "Lovelace",
		MiddleName: &middle,
		Login:      "e2e-" + suffix,
		Email:      "e2e-" + suffix + "@example.com",
		Password:   "test-password-1",
	}
}

func (s *Suite) CreateUser(ctx context.Context, t *testing.T, firstName string) User {
	t.Helper()
	c := s.HTTP(ctx, t)
	user := NewUser(t)
	user.FirstName = firstName
	id := c.RegisterUser(ctx, t, user)
	return User{
		ID:     id,
		Cookie: c.Login(ctx, t, user.Login, user.Password),
	}
}

func (s *Suite) Admin(ctx context.Context, t *testing.T) User {
	t.Helper()
	if s.admin.ID == "" {
		created := s.CreateUser(ctx, t, "Admin")
		require.NoError(t, s.env.BootstrapSuperuser(ctx, created.ID))
		s.admin = created
	}
	return s.admin
}
