package auth

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"certiflow/backend/internal/httpapi"
)

type ctxKey struct{}

func WithUser(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// UserFrom returns the authenticated claims, or nil if the route is unauthenticated.
func UserFrom(ctx context.Context) *Claims {
	c, _ := ctx.Value(ctxKey{}).(*Claims)
	return c
}

// Authenticate reads the token from the "token" cookie, falling back to "Authorization: Bearer".
func Authenticate(secret []byte) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := ""
			if ck, err := r.Cookie("token"); err == nil {
				token = ck.Value
			}
			if token == "" {
				if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
					token = strings.TrimPrefix(h, "Bearer ")
				}
			}
			if token == "" {
				httpapi.Error(w, http.StatusUnauthorized, "Access denied. No token provided.")
				return
			}
			c, err := ParseToken(secret, token)
			if err != nil {
				httpapi.Error(w, http.StatusForbidden, "Invalid or expired token")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), c)))
		})
	}
}

func RequireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := UserFrom(r.Context())
			if c == nil || !slices.Contains(roles, c.Role) {
				httpapi.Error(w, http.StatusForbidden, "Forbidden: Insufficient role")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
