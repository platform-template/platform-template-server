package http

import (
	"net/http"
	"net/url"
	"strings"
	"uuid"
)

// GatewayUser trusts only the private HTTP transport from Gateway. Gateway
// strips all external X-Auth-User values before its Session interceptor runs.
// Direct debug ports are privileged, not an alternative public interface.
func GatewayUser(r *http.Request) (userID uuid.UUID, status int) {
	var values []string
	for name, header := range r.Header {
		if strings.EqualFold(name, "X-Auth-User") {
			values = append(values, header...)
		}
	}
	if len(values) != 1 {
		return uuid.Nil(), http.StatusUnauthorized
	}
	user, err := uuid.Parse(values[0])
	if err != nil || user == uuid.Nil() {
		return uuid.Nil(), http.StatusUnauthorized
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !ValidOrigin(r) {
		return uuid.Nil(), http.StatusForbidden
	}
	return user, 0
}

// ValidOrigin also supports services that enforce Origin on safe methods.
func ValidOrigin(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) == 0 || (len(origins) == 1 && origins[0] == "") {
		return true
	}
	if len(origins) != 1 {
		return false
	}
	origin, err := url.Parse(origins[0])
	return err == nil && origin.Host == r.Host && (origin.Scheme == "http" || origin.Scheme == "https")
}
