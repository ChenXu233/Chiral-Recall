package main

import (
	"context"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/ChenXu233/Chiral-Recall/docs"
	"github.com/ChenXu233/Chiral-Recall/frontend"
	"github.com/ChenXu233/Chiral-Recall/internal/attrib"
	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/cost"
	"github.com/ChenXu233/Chiral-Recall/internal/dataset"
	"github.com/ChenXu233/Chiral-Recall/internal/optimizer"
	"github.com/ChenXu233/Chiral-Recall/internal/server"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// @title Chiral-Recall API
// @version 1.0
// @description Cache miss diagnostics proxy API
// @host localhost:9881
// @BasePath /

func main() {
	cfg := loadConfig()
	if cfg.OptimizerMode != optimizer.ModeOff {
		log.Printf("WARNING: optimizer mode %s is enabled; S2 can rewrite the message prefix and change conversation semantics", cfg.OptimizerMode)
	}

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
			UpstreamURL:      cfg.UpstreamURL,
			UpstreamProvider: cfg.UpstreamProvider,
			TTL:              time.Duration(cfg.TTLSeconds) * time.Second,
			UnitTTL:          time.Duration(cfg.UnitTTLSeconds) * time.Second,
			UnitInterval:     cfg.UnitIntervalTokens,
			OptimizerMode:    cfg.OptimizerMode,
		},
	)

	log.Printf("upstream identity mechanism: %s", proxy.IdentityProvider())

	// Training-data recording is opt-in: nothing is written unless the operator
	// sets DATASET_ENABLED=true.
	if cfg.DatasetEnabled {
		proxy.SetRecorder(dataset.NewRecorder(cfg.DatasetDir))
		log.Printf("dataset recording enabled: writing clean sequences to %s", cfg.DatasetDir)
	}

	// Initialize dashboard.
	dashboard := server.NewDashboard(sqliteStore, blobStore)
	events := server.NewEventHub()
	proxy.SetEventHub(events)
	dashboard.SetEventHub(events)
	dashboard.SetOptimizer(opt, time.Duration(cfg.UnitTTLSeconds)*time.Second)
	dashboard.SetPricing(cfg.Pricing)
	if cfg.Pricing.Enabled() {
		log.Printf("cost metrics enabled: %s input=%.4f cached=%.4f write=%.4f output=%.4f per 1M",
			cfg.Pricing.Currency, cfg.Pricing.InputPerM, cfg.Pricing.CachedInputPerM,
			cfg.Pricing.CacheWritePerM, cfg.Pricing.OutputPerM)
	} else if cfg.Pricing.InputPerM > 0 || cfg.Pricing.CachedInputPerM > 0 || cfg.Pricing.OutputPerM > 0 {
		log.Printf("cost metrics disabled: set PRICE_INPUT_PER_M, PRICE_CACHED_INPUT_PER_M and PRICE_OUTPUT_PER_M together")
	}

	// Create embedded dashboard file system for production.
	dashSub, err := fs.Sub(frontend.DistFS, "dist")
	if err != nil {
		log.Fatalf("sub filesystem: %v", err)
	}
	// Register routes via handler with embedded dashboard filesystem.
	handler := server.NewHandler(proxy, dashboard, http.FS(dashSub))
	mux := handler.(*http.ServeMux)

	// The hand-maintained spec is embedded; serve the same document the repo
	// keeps in docs/swagger.json.
	serveSpec := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(docs.SwaggerJSON)
	}
	mux.HandleFunc("/swagger.json", serveSpec)
	mux.HandleFunc("/openapi.json", serveSpec)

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

	log.Printf("Chiral-Recall %s proxy listening on :%d", version, cfg.Port)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}

// Config holds the application configuration loaded from environment variables.
type Config struct {
	UpstreamURL string
	// UpstreamProvider overrides identity-mechanism detection (for example when
	// UPSTREAM_URL points at a gateway in front of OpenAI). Empty = auto.
	UpstreamProvider string
	Port             int
	DataDir          string
	TTLSeconds       int
	UnitTTLSeconds   int
	// UnitIntervalTokens enables fixed-interval cache units. DeepSeek does not
	// publish its block size, so this stays off until calibration suggests one.
	UnitIntervalTokens int
	Pricing            cost.Pricing
	OptimizerMode      optimizer.Mode
	// DatasetEnabled stores clean conversations as local training data.
	// Off by default: turning it on writes every prompt to disk.
	DatasetEnabled bool
	DatasetDir     string
}

func loadConfig() Config {
	return Config{
		UpstreamURL:        getEnv("UPSTREAM_URL", ""),
		UpstreamProvider:   getEnv("UPSTREAM_PROVIDER", ""),
		Port:               getEnvInt("PORT", 9881),
		DataDir:            getEnv("DATA_DIR", "/data"),
		TTLSeconds:         getEnvInt("TTL_SECONDS", 86400),
		UnitTTLSeconds:     getEnvInt("UNIT_TTL_SECONDS", 21600),
		UnitIntervalTokens: getEnvInt("UNIT_INTERVAL_TOKENS", 0),
		Pricing: cost.Pricing{
			Currency:        getEnv("PRICE_CURRENCY", "USD"),
			InputPerM:       getEnvFloat("PRICE_INPUT_PER_M", 0),
			CachedInputPerM: getEnvFloat("PRICE_CACHED_INPUT_PER_M", 0),
			CacheWritePerM:  getEnvFloat("PRICE_CACHE_WRITE_PER_M", 0),
			OutputPerM:      getEnvFloat("PRICE_OUTPUT_PER_M", 0),
		},
		OptimizerMode:  optimizerModeFromEnv(),
		DatasetEnabled: getEnvBool("DATASET_ENABLED", false),
		DatasetDir:     getEnv("DATASET_DIR", getEnv("DATA_DIR", "/data")+"/dataset"),
	}
}

func optimizerModeFromEnv() optimizer.Mode {
	mode, err := optimizer.ParseMode(getEnv("OPTIMIZER_MODE", ""))
	if err != nil {
		log.Printf("invalid OPTIMIZER_MODE: %v; using off", err)
		return optimizer.ModeOff
	}
	if mode == optimizer.ModeOff && getEnvBool("ENABLE_OPTIMIZER", false) {
		log.Println("ENABLE_OPTIMIZER is deprecated; mapping it to OPTIMIZER_MODE=s2")
		return optimizer.ModeS2
	}
	return mode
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

func getEnvFloat(key string, fallback float64) float64 {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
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
