// AI-log: written by an agent (Claude) from the owner's design and his metrics-alerting context key; the owner chose the cookie, the middleware and UserID.

package handler

import (
	"context"
	"fmt"
	"net/http"
)

const tokenCookie = "token"

// userIDKey is unexported, so no other package can put a user id in a context or read one out
// except through RequireAuth and UserID.
type userIDKey struct{}

// RequireAuth answers 401 unless the request carries a token cookie that auth accepts, and hands
// the user id to the handler behind it through the request context.
func RequireAuth(auth Auth) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(tokenCookie)
			if err != nil {
				http.Error(w, "no token cookie", http.StatusUnauthorized)
				return
			}
			id, err := auth.UserID(c.Value)
			if err != nil {
				http.Error(w, fmt.Sprintf("bad token: %v", err), http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userIDKey{}, id)))
		})
	}
}

// UserID returns the user id RequireAuth put in ctx. false means the request did not pass
// RequireAuth.
func UserID(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(userIDKey{}).(int64)
	return id, ok
}
