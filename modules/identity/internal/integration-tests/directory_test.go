package integration_tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	identityapi "identity/api/server/internalapi"

	"github.com/stretchr/testify/require"
)

const (
	usersPath     = "/api/v1/identity/users"
	directoryPath = "/api/v1/identity/directory"
)

type directoryTestPage struct {
	Users   []map[string]any `json:"users"`
	HasNext bool             `json:"hasNext"`
}

func createDirectoryTestUser(t *testing.T, data *identityapi.CreateUserRequest) string {
	t.Helper()
	client := identityClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	created, err := client.CreateUser(ctx, data)
	require.NoError(t, err)
	require.NotEmpty(t, created.GetUserId())
	return created.GetUserId()
}

func requestDirectory(t *testing.T, actorID, path string, status int, result any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+testEnv.conf.HTTP.Address+path, http.NoBody)
	require.NoError(t, err)
	req.Header.Set("X-Auth-User", actorID)
	response, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer response.Body.Close()

	require.Equal(t, status, response.StatusCode)
	if result != nil {
		require.NoError(t, json.NewDecoder(response.Body).Decode(result))
	}
}

func directoryPagePath(path, search string, limit, offset int) string {
	query := url.Values{}
	query.Set("search", search)
	query.Set("limit", strconv.Itoa(limit))
	query.Set("offset", strconv.Itoa(offset))
	return path + "?" + query.Encode()
}

func TestIdentityHTTPAdminSearch(t *testing.T) {
	id := createDirectoryTestUser(t, &identityapi.CreateUserRequest{
		FirstName:  "Алексей",
		LastName:   "Синицын",
		MiddleName: stringPointer("Петрович"),
		Login:      "admin-search-sinitsin",
		Email:      "contact-fio@example.com",
	})

	for _, search := range []string{"Синицын Алексей Петрович", "admin-search-sin", "contact-fio@"} {
		t.Run(search, func(t *testing.T) {
			var page directoryTestPage
			requestDirectory(t, id, directoryPagePath(usersPath, search, 10, 0), http.StatusOK, &page)

			require.Len(t, page.Users, 1)
			require.Equal(t, id, page.Users[0]["userId"])
			require.Equal(t, "admin-search-sinitsin", page.Users[0]["login"])
			require.Equal(t, "contact-fio@example.com", page.Users[0]["email"])
			require.False(t, page.HasNext)
		})
	}
}

func TestIdentityHTTPAdminPagination(t *testing.T) {
	second := createDirectoryTestUser(t, &identityapi.CreateUserRequest{
		FirstName: "Berta",
		LastName:  "PagingFixture",
		Login:     "paging-berta",
		Email:     "paging-berta@example.com",
	})
	first := createDirectoryTestUser(t, &identityapi.CreateUserRequest{
		FirstName: "Anna",
		LastName:  "PagingFixture",
		Login:     "paging-anna",
		Email:     "paging-anna@example.com",
	})

	var firstPage, secondPage, emptyPage directoryTestPage
	requestDirectory(t, first, directoryPagePath(usersPath, "PagingFixture", 1, 0), http.StatusOK, &firstPage)
	requestDirectory(t, first, directoryPagePath(usersPath, "PagingFixture", 1, 1), http.StatusOK, &secondPage)
	requestDirectory(t, first, directoryPagePath(usersPath, "PagingFixture", 1, 2), http.StatusOK, &emptyPage)

	require.Len(t, firstPage.Users, 1)
	require.Equal(t, first, firstPage.Users[0]["userId"])
	require.True(t, firstPage.HasNext)
	require.Len(t, secondPage.Users, 1)
	require.Equal(t, second, secondPage.Users[0]["userId"])
	require.False(t, secondPage.HasNext)
	require.NotNil(t, emptyPage.Users)
	require.Empty(t, emptyPage.Users)
	require.False(t, emptyPage.HasNext)
}

func TestIdentityHTTPSearchTreatsWildcardsLiterally(t *testing.T) {
	literal := createDirectoryTestUser(t, &identityapi.CreateUserRequest{
		FirstName: "Pattern%_Target",
		LastName:  "LiteralFixture",
		Login:     "literal-pattern",
		Email:     "literal-pattern@example.com",
	})
	createDirectoryTestUser(t, &identityapi.CreateUserRequest{
		FirstName: "PatternXYTarget",
		LastName:  "LiteralFixture",
		Login:     "wildcard-decoy",
		Email:     "wildcard-decoy@example.com",
	})

	for _, path := range []string{usersPath, directoryPath} {
		t.Run(path, func(t *testing.T) {
			var page directoryTestPage
			requestDirectory(t, literal, directoryPagePath(path, "Pattern%_Target", 10, 0), http.StatusOK, &page)

			require.Len(t, page.Users, 1)
			require.Equal(t, literal, page.Users[0]["userId"])
			require.False(t, page.HasNext)
		})
	}
}

func TestIdentityHTTPDirectorySearchReturnsOnlyDisplayData(t *testing.T) {
	actor := createDirectoryTestUser(t, &identityapi.CreateUserRequest{
		FirstName: "Sharing",
		LastName:  "Actor",
		Login:     "sharing-actor",
		Email:     "sharing-actor@example.com",
	})
	target := createDirectoryTestUser(t, &identityapi.CreateUserRequest{
		FirstName:  "Grace",
		LastName:   "Hopper",
		MiddleName: stringPointer("Brewster"),
		Login:      "directory-private-login",
		Email:      "directory-private-contact@example.com",
	})

	for _, search := range []string{"Hopper Grace", "directory-private-login", "directory-private-contact@example.com"} {
		t.Run(search, func(t *testing.T) {
			var page directoryTestPage
			requestDirectory(t, actor, directoryPagePath(directoryPath, search, 10, 0), http.StatusOK, &page)

			require.Len(t, page.Users, 1)
			require.Equal(t, map[string]any{
				"userId":     target,
				"firstName":  "Grace",
				"lastName":   "Hopper",
				"middleName": "Brewster",
			}, page.Users[0])
			require.False(t, page.HasNext)
		})
	}
}

func TestIdentityHTTPDirectoryDoesNotSearchPartialContactData(t *testing.T) {
	id := createDirectoryTestUser(t, &identityapi.CreateUserRequest{
		FirstName: "John",
		LastName:  "DirectoryPrivacy",
		Login:     "privacy-sensitive-login",
		Email:     "privacy-secret-contact@example.com",
	})

	for _, search := range []string{"privacy-sensitive", "privacy-secret-contact@"} {
		t.Run(search, func(t *testing.T) {
			var page directoryTestPage
			requestDirectory(t, id, directoryPagePath(directoryPath, search, 10, 0), http.StatusOK, &page)

			require.NotNil(t, page.Users)
			require.Empty(t, page.Users)
			require.False(t, page.HasNext)
		})
	}
}

func TestIdentityHTTPUserLookup(t *testing.T) {
	id := createDirectoryTestUser(t, &identityapi.CreateUserRequest{
		FirstName: "Lookup",
		LastName:  "Fixture",
		Login:     "lookup-private-login",
		Email:     "lookup-private@example.com",
	})

	var full, display map[string]any
	requestDirectory(t, id, usersPath+"/"+id, http.StatusOK, &full)
	requestDirectory(t, id, directoryPath+"/"+id, http.StatusOK, &display)

	require.Equal(t, id, full["userId"])
	require.Equal(t, "lookup-private-login", full["login"])
	require.Equal(t, "lookup-private@example.com", full["email"])
	require.Equal(t, map[string]any{
		"userId":    id,
		"firstName": "Lookup",
		"lastName":  "Fixture",
	}, display)
}

func TestIdentityHTTPDirectoryRequiresAuthentication(t *testing.T) {
	const id = "b445a04c-38c2-4708-96bf-ec4e2eb98fcb"
	for _, path := range []string{
		usersPath,
		usersPath + "/" + id,
		directoryPath + "?search=Fixture",
		directoryPath + "/" + id,
	} {
		t.Run(path, func(t *testing.T) {
			requestDirectory(t, "", path, http.StatusUnauthorized, nil)
		})
	}
}
