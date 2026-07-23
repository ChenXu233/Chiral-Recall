package server

import "net/http"

// NewHandler registers proxy, dashboard, and utility routes on an http.ServeMux.
func NewHandler(proxy *Proxy, dashboard *Dashboard) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", proxy.HandleRequest) // OpenAI
	mux.HandleFunc("/v1/messages", proxy.HandleRequest)          // Anthropic
	// Dashboard API routes.
	if dashboard != nil {
		mux.Handle("/api/", http.StripPrefix("/api", http.HandlerFunc(dashboard.ServeAPI)))
		// Serve static dashboard assets in development (from project root).
		mux.Handle("/dashboard/", http.StripPrefix("/dashboard/", http.FileServer(http.Dir("web/dashboard"))))
	}
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})
	return mux
}
