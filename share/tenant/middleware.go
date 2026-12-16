package tenant

import "net/http"

// Resolver works out which tenant an HTTP request belongs to. An error means that it couldn't be looked up now.
type Resolver interface {
	Resolve(r *http.Request) (ID, error)
}

// DefaultResolver resolves every request to the Default tenant (standalone).
type DefaultResolver struct{}

// Resolve always returns Default.
func (DefaultResolver) Resolve(*http.Request) (ID, error) { return Default, nil }

// unavailable is an answer like the API's own errors (api.ErrorPayload).
const unavailable = `{"errors":[{"code":"","title":"The server is temporarily unavailable. Try again in a moment.","detail":""}]}`

// Middleware puts the resolved tenant on the request context. A request whose tenant can't be looked up now gets
// 503, which clients may try again, and one without a tenant 404 "unknown tenant"; neither reaches the next handler.
// failed, if not nil, is told why a lookup failed.
func Middleware(res Resolver, failed func(err error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, err := res.Resolve(r)
			if err != nil {
				if failed != nil && r.Context().Err() == nil {
					failed(err)
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "2")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(unavailable))
				return
			}
			if id == "" {
				http.Error(w, "unknown tenant", http.StatusNotFound)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithID(r.Context(), id)))
		})
	}
}
