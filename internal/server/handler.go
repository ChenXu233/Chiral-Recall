package server

import "net/http"

// NewHandler registers diagnostic routes, dashboard routes, and a catch-all
// passthrough. The passthrough is important for OpenAI-compatible clients,
// which probe /v1/models, /v1/responses, count_tokens, files, etc.
func NewHandler(proxy *Proxy, dashboard *Dashboard, dashFS http.FileSystem) http.Handler {
	mux := http.NewServeMux()

	// Diagnostic endpoints: only these two paths are decoded and recorded.
	mux.HandleFunc("/v1/chat/completions", proxy.HandleRequest) // OpenAI-compatible
	mux.HandleFunc("/v1/messages", proxy.HandleRequest)         // Anthropic

	if dashboard != nil {
		mux.Handle("/api/", http.HandlerFunc(dashboard.ServeAPI))
	}
	if dashFS != nil {
		mux.Handle("/dashboard/", http.StripPrefix("/dashboard/", http.FileServer(dashFS)))
	}
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	// Everything else is proxied untouched: /v1/models, /v1/responses,
	// /v1/embeddings, /v1/messages/count_tokens, custom gateway routes, ...
	mux.Handle("/", proxy)
	return mux
}
