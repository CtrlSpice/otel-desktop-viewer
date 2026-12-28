package server

import "net/http"

// serveImportConfig reports the OTLP receiver ports configured for CLI and UI imports.
func (s *HTTPServer) serveImportConfig(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.host.otlpHTTPPort <= 0 {
		http.Error(w, "OTLP HTTP import is not configured", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		OTLPHTTPPort int `json:"otlpHttpPort"`
		OTLPGRPCPort int `json:"otlpGrpcPort,omitempty"`
	}{
		OTLPHTTPPort: s.host.otlpHTTPPort,
		OTLPGRPCPort: s.host.otlpGRPCPort,
	})
}
