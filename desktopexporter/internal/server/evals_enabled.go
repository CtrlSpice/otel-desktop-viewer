//go:build evals

package server

import "net/http"

func (*Server) registerEvals(mux *http.ServeMux, spa http.Handler) {
	mux.Handle("/evals", spa)
	mux.Handle("/evals/", spa)
	for _, path := range []string{"/api/evals", "/api/evals/"} {
		mux.Handle(path, http.NotFoundHandler())
	}
}
