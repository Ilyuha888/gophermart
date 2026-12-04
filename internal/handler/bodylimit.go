// AI-log: written by an agent (Claude) from the owner's design; the owner chose the limit, its place in the chain and the status code.

package handler

import "net/http"

// maxBodyBytes is far more than any valid request body.
const maxBodyBytes = 1 << 20

// WithBodyLimit fails the read of a body over maxBodyBytes. It comes after WithGzip, so it counts
// unpacked bytes.
func WithBodyLimit(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		h.ServeHTTP(w, r)
	})
}
