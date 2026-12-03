//go:build !evals

package server

import "net/http"

func (*Server) registerEvals(mux *http.ServeMux, _ http.Handler) {
	// Keep extensionless Evals URLs out of the shared SPA fallback.
	for _, path := range []string{"/evals", "/evals/", "/api/evals", "/api/evals/"} {
		mux.Handle(path, http.NotFoundHandler())
	}
}
