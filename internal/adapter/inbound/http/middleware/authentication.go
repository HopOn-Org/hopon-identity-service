package middleware

import (
	"context"
	"net/http"
	"strings"

	"hopon-identity-service/internal/platform/security"
)

type authenticatedUserKey struct{}

type TokenValidator interface {
	Validate(ctx context.Context, token string) (security.AuthenticatedUser, error)
}

func Authentication(validator TokenValidator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			header := r.Header.Get("Authorization")

			scheme, token, ok := strings.Cut(header, " ")
			if !ok ||
				!strings.EqualFold(scheme, "Bearer") ||
				token == "" ||
				strings.TrimSpace(token) != token {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			user, err := validator.Validate(r.Context(), token)
			if err != nil {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			ctx := context.WithValue(
				r.Context(),
				authenticatedUserKey{},
				user,
			)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func CurrentUser(ctx context.Context) (security.AuthenticatedUser, bool) {
	user, ok := ctx.Value(authenticatedUserKey{}).(security.AuthenticatedUser)
	return user, ok
}
