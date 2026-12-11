package public

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	publicapi "mealplanner/api/server/publicapi"
	"mealplanner/internal/mealplanner/app"

	"github.com/distributed-programming-2026/go-sdk/pkg/logging"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/go-chi/chi/v5"

	runtimehttp "github.com/distributed-programming-2026/lib/runtime/http"
	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"
)

func Register(
	svc *app.Service,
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
			router.Use(authenticatePlans)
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
			strict := publicapi.NewStrictHandlerWithOptions(NewHandler(svc), nil, publicapi.StrictHTTPServerOptions{
				ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
					logger.ErrorContext(r.Context(), "public API request failed", logging.Error(err))
					if errors.Is(err, jsonnumber.ErrUnsafeInteger) {
						http.Error(
							w,
							"nutrition value exceeds the safe JSON integer range",
							http.StatusInternalServerError,
						)
						return
					}
					http.Error(w, "internal server error", http.StatusInternalServerError)
				},
			})
			publicapi.HandlerFromMux(strict, router)
		})
		return nil
	}, nil
}

type userIDKey struct{}

func authenticatePlans(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const base = "/api/public/v1/meal-plans"
		const items = "/api/public/v1/meal-items"
		if r.URL.Path != base && !strings.HasPrefix(r.URL.Path, base+"/") &&
			r.URL.Path != items && !strings.HasPrefix(r.URL.Path, items+"/") {
			next.ServeHTTP(w, r)
			return
		}
		userID, status := runtimehttp.GatewayUser(r)
		if status != 0 {
			http.Error(w, http.StatusText(status), status)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userIDKey{}, userID)))
	})
}
