package requestid

import (
	api "github.com/distributed-programming-2026/lib/gateway/interceptor"
	"strings"
)

func SingleHeader(headers []*api.Header, name string) string {
	var value string
	found := false
	for _, header := range headers {
		if !strings.EqualFold(header.GetKey(), name) {
			continue
		}
		if found {
			return ""
		}
		found = true
		value = header.GetValue()
	}
	return value
}
