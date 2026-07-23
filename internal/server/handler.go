package server

import "net/http"

// NewHandler registers the proxy and utility routes on an http.ServeMux.
// Proxy routes are registered for both OpenAI and Anthropic API paths.
// Dashboard routes will be added once the Dashboard component is implemented.
func NewHandler(proxy *Proxy) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", proxy.HandleRequest) // OpenAI
	mux.HandleFunc("/v1/messages", proxy.HandleRequest)          // Anthropic
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})
	return mux
}
