package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"bff/internal/bff/app"

	"github.com/stretchr/testify/require"
)

func TestRecipePreviewDoesNotConvertNutritionNumbers(t *testing.T) {
	id := uuid.New().String()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"recipes":[{"id":%q,"name":"Historical recipe","role":"viewer",
			"servings":9007199254740991,"ingredients":[{"quantity":9007199254740991}]}]}`, id)
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL)
	require.NoError(t, err)

	resources, err := client.Resources(t.Context(), "token", "recipes")

	require.NoError(t, err)
	require.Equal(
		t,
		[]app.HomeResource{{Module: "recipes", ID: id, Name: "Historical recipe", Role: "viewer"}},
		resources,
	)
}

func TestRecipePreviewUnavailableForUnsafeUpstreamNumbers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nutrition value exceeds the safe JSON integer range", http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL)
	require.NoError(t, err)

	resources, err := client.Resources(t.Context(), "token", "recipes")

	require.ErrorIs(t, err, app.ErrUnavailable)
	require.Nil(t, resources)
}
