package healthcheck

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// CheckHTTP verifies a readiness endpoint without following redirects.
// Docker owns the polling policy; each invocation makes a single bounded request.
func CheckHTTP(ctx context.Context, address string) error {
	client := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	defer client.CloseIdleConnections()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return fmt.Errorf("create healthcheck request: %w", err)
	}

	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("request health endpoint: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("health endpoint returned %d, expected %d",
			response.StatusCode, http.StatusNoContent)
	}
	return nil
}
