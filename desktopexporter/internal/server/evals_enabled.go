//go:build evals

package server

import "net/http"

func (s *Server) registerEvals(mux *http.ServeMux, spa http.Handler) {
	mux.Handle("/evals", spa)
	mux.Handle("/evals/", spa)
	mux.HandleFunc("POST /api/evals/import", s.evalsImportHandler)
	for _, path := range []string{"/api/evals", "/api/evals/"} {
		mux.Handle(path, http.NotFoundHandler())
	}
}
