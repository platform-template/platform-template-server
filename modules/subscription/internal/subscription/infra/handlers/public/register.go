package public

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	publicapi "subscription/api/server/publicapi"
	"subscription/internal/subscription/app"

	"github.com/distributed-programming-2026/go-sdk/pkg/logging"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/go-chi/chi/v5"

	runtimehttp "github.com/distributed-programming-2026/lib/runtime/http"
)

func Register(
	subscriptions *app.SubscriptionService,
	logger *slog.Logger,
) (runtimehttp.RegisterFunc, error) {
	spec, err := publicapi.GetSwagger()
	if err != nil {
		return nil, err
	}
	validatorRouter, err := legacy.NewRouter(spec)
	if err != nil {
		return nil, err
	}
	return func(router chi.Router) error {
		router.Group(func(router chi.Router) {
			router.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					route, params, err := validatorRouter.FindRoute(r)
					if err == nil {
						err = openapi3filter.ValidateRequest(r.Context(), &openapi3filter.RequestValidationInput{
							Request:    r,
							PathParams: params,
							Route:      route,
							Options: &openapi3filter.Options{
								AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
							},
						})
					}
					if err != nil {
						http.Error(w, "invalid request", http.StatusBadRequest)
						return
					}
					next.ServeHTTP(w, r)
				})
			})
			router.Use(authorizeSubscriptions)
			strict := publicapi.NewStrictHandlerWithOptions(
				NewHandler(subscriptions),
				nil,
				publicapi.StrictHTTPServerOptions{
					ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
						logger.ErrorContext(r.Context(), "subscription request failed", logging.Error(err))
						http.Error(w, "internal server error", http.StatusInternalServerError)
					},
				},
			)
			publicapi.HandlerFromMux(strict, router)
		})
		return nil
	}, nil
}

type actorKey struct{}

func authorizeSubscriptions(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/public/v1/subscriptions" ||
			strings.HasPrefix(r.URL.Path, "/api/public/v1/subscriptions/") ||
			strings.HasPrefix(r.URL.Path, "/api/public/v1/users/") ||
			r.URL.Path == "/api/public/v1/admin/subscription-requests" {
			actor, status := runtimehttp.GatewayUser(r)
			if status != 0 {
				http.Error(w, http.StatusText(status), status)
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		}
		next.ServeHTTP(w, r)
	})
}
