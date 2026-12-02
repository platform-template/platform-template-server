package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
	"uuid"

	"bff/internal/bff/app"

	"github.com/distributed-programming-2026/lib/requestid"
)

const (
	previewLimit     = 20
	maxResponseBytes = 8 << 20
)

type Client struct {
	baseURL string
	http    *http.Client
}

func NewClient(baseURL string) (*Client, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return nil, fmt.Errorf("invalid gateway URL")
	}
	return &Client{
		baseURL: parsed.Scheme + "://" + parsed.Host,
		http: &http.Client{
			Timeout:       5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type resource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type resourceEndpoint struct {
	path string
	key  string
}

var endpoints = map[string]resourceEndpoint{
	"inventory":   {path: "/inventory/api/public/v1/inventories", key: "inventories"},
	"recipes":     {path: "/recipes/api/public/v1/recipes?limit=20", key: "recipes"},
	"shopping":    {path: "/shopping/api/public/v1/shopping-lists", key: "lists"},
	"mealplanner": {path: "/mealplanner/api/public/v1/meal-plans", key: "plans"},
}

func (c *Client) Resources(ctx context.Context, token, module string) ([]app.HomeResource, error) {
	endpoint, ok := endpoints[module]
	if !ok {
		return nil, app.ErrUnavailable
	}
	var response map[string][]resource
	if err := c.get(ctx, token, endpoint.path, &response); err != nil {
		return nil, err
	}
	items, ok := response[endpoint.key]
	if !ok || items == nil {
		return nil, app.ErrUnavailable
	}
	if len(items) > previewLimit {
		items = items[:previewLimit]
	}
	result := make([]app.HomeResource, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		id, err := uuid.Parse(item.ID)
		if err != nil || id == uuid.Nil() || item.Name == "" {
			return nil, app.ErrUnavailable
		}
		switch item.Role {
		case "owner", "editor", "viewer":
		default:
			return nil, app.ErrUnavailable
		}
		if seen[id.String()] {
			return nil, app.ErrUnavailable
		}
		seen[id.String()] = true
		result = append(result, app.HomeResource{Module: module, ID: id.String(), Name: item.Name, Role: item.Role})
	}
	return result, nil
}

func (c *Client) UnreadCount(ctx context.Context, token string) (int64, error) {
	var response struct {
		Count *int64 `json:"count"`
	}
	if err := c.get(ctx, token, "/notifications/api/public/v1/notifications/unread-count", &response); err != nil {
		return 0, err
	}
	if response.Count == nil || *response.Count < 0 {
		return 0, app.ErrUnavailable
	}
	return *response.Count, nil
}

func (c *Client) get(ctx context.Context, token, path string, result any) error {
	// This cookie is forwarded in a request, never set in a browser response.
	cookie := &http.Cookie{Name: "session", Value: token} // #nosec G124
	if token == "" || cookie.Valid() != nil {
		return app.ErrUnauthenticated
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, http.NoBody)
	if err != nil {
		return app.ErrUnavailable
	}
	req.AddCookie(cookie)
	req.Header.Set("Accept", "application/json")
	if token := requestid.Token(ctx); token != "" {
		req.Header.Set(requestid.ForwardHeader, token)
	}
	response, err := c.http.Do(req)
	if err != nil {
		return app.ErrUnavailable
	}
	defer response.Body.Close()
	if requestid.Token(ctx) != "" && response.Header.Get(requestid.Header) != requestid.ID(ctx) {
		return app.ErrUnavailable
	}
	if response.StatusCode == http.StatusUnauthorized {
		return app.ErrUnauthenticated
	}
	if response.StatusCode != http.StatusOK {
		return app.ErrUnavailable
	}
	// Read one extra byte so a truncated response cannot masquerade as EOF.
	body := &io.LimitedReader{R: response.Body, N: maxResponseBytes + 1}
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(result); err != nil {
		return app.ErrUnavailable
	}
	if err := decoder.Decode(new(any)); err != io.EOF || body.N == 0 {
		return app.ErrUnavailable
	}
	return nil
}
