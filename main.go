package main
// @title Chiral-Recall API
// @version 1.0
// @description Cache miss diagnostics proxy API
// @host localhost:9000
// @BasePath /

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/chiral-recall/chiral-recall/internal/attrib"
	"github.com/chiral-recall/chiral-recall/internal/cache"
	"github.com/chiral-recall/chiral-recall/internal/optimizer"
	"github.com/chiral-recall/chiral-recall/internal/server"
	"github.com/chiral-recall/chiral-recall/internal/storage"
)

//go:embed web/dashboard/*.html web/dashboard/*.js web/dashboard/*.css
var dashboardFS embed.FS

func main() {
	cfg := loadConfig()

	// Initialize storage directories.
	if err := os.MkdirAll(cfg.DataDir+"/blobs", 0755); err != nil {
		log.Fatalf("create data dir: %v", err)
	}

	sqliteStore, err := storage.NewSQLiteStore(cfg.DataDir + "/meta.db")
	if err != nil {
		log.Fatalf("init sqlite: %v", err)
	}
	defer sqliteStore.Close()

	blobStore := storage.NewBlobStore(cfg.DataDir)

	// Initialize cache and attribution.
	tree := cache.New()
	attributor := attrib.New(tree, blobStore)
	opt := optimizer.New()

	// Initialize proxy using the constructor (fields are unexported).
	proxy := server.NewProxy(
		attributor,
		tree,
		blobStore,
		sqliteStore,
		opt,
		server.ProxyConfig{
			Provider:        cfg.Provider,
			UpstreamURL:     cfg.UpstreamURL,
			APIKey:          cfg.APIKey,
			TTL:             time.Duration(cfg.TTLSeconds) * time.Second,
			EnableOptimizer: cfg.EnableOptimizer,
		},
	)

	// Initialize dashboard.
	dashboard := server.NewDashboard(sqliteStore, blobStore)

	// Create embedded dashboard file system for production.
	dashSub, err := fs.Sub(dashboardFS, "web/dashboard")
	if err != nil {
		log.Fatalf("sub filesystem: %v", err)
	}
	dashFileServer := http.FileServer(http.FS(dashSub))

	// Register routes.
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", proxy.HandleRequest)
	mux.HandleFunc("/v1/messages", proxy.HandleRequest)

	// Dashboard API and embedded static files.
	if dashboard != nil {
		mux.Handle("/api/", http.StripPrefix("/api", http.HandlerFunc(dashboard.ServeAPI)))
		mux.Handle("/dashboard/", http.StripPrefix("/dashboard/", dashFileServer))
	}

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	// Start background TTL cleanup.
	ttl := time.Duration(cfg.TTLSeconds) * time.Second
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			removed := tree.RemoveExpired(ttl, time.Now())
			if removed > 0 {
				log.Printf("evicted %d expired sessions", removed)
			}
		}
	}()

	// Start HTTP server with graceful shutdown.
	srv := &http.Server{
		Addr:    ":" + strconv.Itoa(cfg.Port),
		Handler: mux,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("shutting down...")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}()

	log.Printf("Chiral-Recall proxy listening on :%d", cfg.Port)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}

// Config holds the application configuration loaded from environment variables.
type Config struct {
	Provider        string
	UpstreamURL     string
	APIKey          string
	Port            int
	DataDir         string
	TTLSeconds      int
	EnableOptimizer bool
}

func loadConfig() Config {
	return Config{
		Provider:        getEnv("PROVIDER", ""),
		UpstreamURL:     getEnv("UPSTREAM_URL", ""),
		APIKey:          getEnv("API_KEY", ""),
		Port:            getEnvInt("PORT", 9000),
		DataDir:         getEnv("DATA_DIR", "/data"),
		TTLSeconds:      getEnvInt("TTL_SECONDS", 300),
		EnableOptimizer: getEnvBool("ENABLE_OPTIMIZER", false),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		return v == "true" || v == "1" || v == "yes"
	}
	return fallback
}
