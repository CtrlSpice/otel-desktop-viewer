package server

import "net/http"

func (s *HTTPServer) registerEvals(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/evals/import", s.serveEvalsImport)
	for _, path := range []string{"/api/evals", "/api/evals/"} {
		mux.Handle(path, http.NotFoundHandler())
	}
}
