//go:build evals

package server

import (
	"net/http"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
)

type evalServer struct{}

func newEvalServer(*store.Store, string, int) evalServer { return evalServer{} }
func (*Server) closeEvals()                              {}

func (*Server) registerEvals(mux *http.ServeMux, spa http.Handler) {
	mux.Handle("/evals", spa)
	mux.Handle("/evals/", spa)
	for _, path := range []string{"/api/evals", "/api/evals/"} {
		mux.Handle(path, http.NotFoundHandler())
	}
}
