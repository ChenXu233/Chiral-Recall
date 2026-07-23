# Chiral-Recall v1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a working HTTP reverse proxy that diagnoses LLM prompt cache misses with byte-level diff reports.

**Architecture:** Single Go binary with three non-blocking pipelines (request routing, response persistence + stream relay, Dashboard API). Internal standard format unifies OpenAI/Anthropic requests. Three-stage session attribution determines if a new request belongs to an existing session. Radix Tree in memory for LCP matching; SQLite + filesystem for persistence.

**Tech Stack:** Go 1.24, standard library `net/http` (no framework), `sergi/go-diff` for diff engine, `mattn/go-sqlite3` for metadata, pure Go Radix Tree, static HTML/JS dashboard embedded via `embed`.

---

## File Map

```
cmd/
  proxy/
    main.go                       # Entry point: parse flags, init modules, start server
internal/
  types/
    request.go                    # Request, Message, Tool, Param structs
    turn.go                       # Turn, Session structs
  adapter/
    adapter.go                    # Decode(provider, raw) → Request, Encode(Request) → raw
    openai.go                     # OpenAI-specific serialization
    anthropic.go                  # Anthropic-specific serialization
  cache/
    radix_tree.go                 # Radix Tree: Insert, LookupLCP, RemoveExpired, Len
  attrib/
    attrib.go                     # Three-stage session attribution orchestrator
    ngram.go                      # Character-level 5-gram Jaccard similarity
  diff/
    diff.go                       # diff engine: GenerateDiff(turnA, turnB) → DiffResult
    diff_test.go                  # Test known input pairs produce expected diff output
  optimizer/
    optimizer.go                  # Optimize(request, baseline) → optimized Request
  storage/
    sqlite.go                     # SQLite: CreateSession, AppendTurn, QuerySessions, QueryTurns
    blob.go                       # Filesystem: SaveBlob, LoadBlob, BlobPath
  server/
    proxy.go                      # Request pipeline orchestration
    streaming.go                  # SSE passthrough: relay + buffer simultaneously
    dashboard.go                  # Dashboard API: /api/sessions, /api/sessions/:id, /api/turns/:id/diff
    handler.go                    # Route registration, middleware
web/
  dashboard/
    index.html                    # Minimal Dashboard: session list + turn timeline + diff view
    app.js                        # Fetch API data, render session list, diff view
    style.css                     # Minimal styling
go.mod
go.sum
Dockerfile
```

---

### Task 1: Foundation — Go module + core types

**Files:**
- Create: `go.mod`
- Create: `internal/types/request.go`
- Create: `internal/types/turn.go`

- [ ] **Step 1: Initialize Go module**

```bash
go mod init github.com/your/chiral-recall
```

- [ ] **Step 2: Define `request.go` — internal standard format types**

```go
package types

// Request is the internal standard format for both OpenAI and Anthropic.
type Request struct {
    Provider   string          // "openai" | "anthropic"
    Model      string
    System     string
    Messages   []Message
    Tools      []Tool
    ToolChoice json.RawMessage // preserved bytes
    Params     []Param         // ordered key-value pairs
    Raw        json.RawMessage // original request bytes — truth for diff
}

type Message struct {
    Role    string      // system | user | assistant | tool
    Content interface{} // string | []ContentBlock
}

type Tool struct {
    Name   string
    Schema json.RawMessage // parameters schema, as-is
    Raw    json.RawMessage // original tool definition bytes
}

type Param struct {
    Key   string
    Value json.RawMessage
}
```

- [ ] **Step 3: Define `turn.go` — Session and Turn types**

```go
type Session struct {
    ID         string    `json:"id"`
    Provider   string    `json:"provider"`
    Model      string    `json:"model"` // first request's model
    TurnCount  int       `json:"turn_count"`
    CacheHits  int       `json:"cache_hits"`
    CacheMisses int      `json:"cache_misses"`
    CreatedAt  time.Time `json:"created_at"`
    UpdatedAt  time.Time `json:"updated_at"`
}

type Turn struct {
    ID           string    `json:"id"`
    SessionID    string    `json:"session_id"`
    TurnNumber   int       `json:"turn_number"`
    Timestamp    time.Time `json:"timestamp"`
    CacheHit     *bool     `json:"cache_hit"` // nil until response backfilled
    SimulatedHit bool      `json:"simulated_hit"`
    DiffType     string    `json:"diff_type,omitempty"` // from classification
    TokenUsage   *Usage    `json:"token_usage,omitempty"`
}

type Usage struct {
    InputTokens        int `json:"input_tokens"`
    OutputTokens       int `json:"output_tokens"`
    CachedInputTokens  int `json:"cached_input_tokens"`
}
```

- [ ] **Step 4: Commit** `go.mod`, `internal/types/`

---

### Task 2: Storage — SQLite metadata + filesystem blobs

**Files:**
- Create: `internal/storage/sqlite.go`
- Create: `internal/storage/blob.go`
- Test: `internal/storage/sqlite_test.go`
- Test: `internal/storage/blob_test.go`

**Dependencies:** Task 1 (types)

- [ ] **Step 1: Write the failing test** — create session -> query session -> verify round-trip

```go
func TestCreateAndQuerySession(t *testing.T) {
    db := NewSQLiteStore(":memory:")
    defer db.Close()

    s := &types.Session{ID: "ses_001", Provider: "openai", Model: "gpt-4o"}
    err := db.CreateSession(s)
    if err != nil {
        t.Fatal(err)
    }

    got, err := db.GetSession("ses_001")
    if err != nil {
        t.Fatal(err)
    }
    if got.Provider != "openai" {
        t.Errorf("expected openai, got %s", got.Provider)
    }
}
```

- [ ] **Step 2: Run the test, confirm it fails** (no code yet)

- [ ] **Step 3: Implement `sqlite.go`** — `mattn/go-sqlite3` driver, schema migration:

```sql
CREATE TABLE IF NOT EXISTS sessions (
    id TEXT PRIMARY KEY,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    turn_count INTEGER DEFAULT 0,
    cache_hits INTEGER DEFAULT 0,
    cache_misses INTEGER DEFAULT 0,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS turns (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES sessions(id),
    turn_number INTEGER NOT NULL,
    timestamp DATETIME DEFAULT CURRENT_TIMESTAMP,
    cache_hit BOOLEAN,
    simulated_hit BOOLEAN NOT NULL DEFAULT 0,
    diff_type TEXT,
    input_tokens INTEGER,
    output_tokens INTEGER,
    cached_input_tokens INTEGER
);
```

Methods: `CreateSession`, `GetSession`, `ListSessions`, `AppendTurn`, `GetSessionTurns`, `UpdateTurnCacheHit`

- [ ] **Step 4: Run tests, confirm they pass**

- [ ] **Step 5: Write the failing blob test** — save blob, load blob, verify match

```go
func TestSaveAndLoadBlob(t *testing.T) {
    store := NewBlobStore(t.TempDir())
    data := []byte(`{"test": true}`)
    path, err := store.Save("ses_001", 1, "raw", data)
    if err != nil {
        t.Fatal(err)
    }

    loaded, err := store.Load("ses_001", 1, "raw")
    if err != nil {
        t.Fatal(err)
    }
    if !bytes.Equal(data, loaded) {
        t.Errorf("loaded data does not match")
    }
    _ = path // verify path matches expected structure
}
```

- [ ] **Step 6: Implement `blob.go`** — directory structure `/data/blobs/{session_id}/{turn_number}_{suffix}.json`

```go
type BlobStore struct {
    root string
}

func (b *BlobStore) Save(sessionID string, turnNumber int, suffix string, data []byte) (string, error)
func (b *BlobStore) Load(sessionID string, turnNumber int, suffix string) ([]byte, error)
func (b *BlobStore) BlobPath(sessionID string, turnNumber int, suffix string) string
```

Two suffixes: `"raw"` and `"optimized"`.

- [ ] **Step 7: Run tests, confirm they pass**

- [ ] **Step 8: Commit** `internal/storage/`

---

### Task 3: Adapter — provider decode/encode

**Files:**
- Create: `internal/adapter/adapter.go`
- Create: `internal/adapter/openai.go`
- Create: `internal/adapter/anthropic.go`
- Test: `internal/adapter/adapter_test.go`

**Dependencies:** Task 1 (types)

- [ ] **Step 1: Write the failing round-trip test** — encode a known request, decode it, verify types

```go
func TestOpenAIRoundTrip(t *testing.T) {
    raw := `{
        "model": "gpt-4o",
        "messages": [
            {"role": "system", "content": "You are helpful"},
            {"role": "user", "content": "Hello"}
        ],
        "temperature": 0.7
    }`
    req, err := Decode("openai", []byte(raw))
    if err != nil {
        t.Fatal(err)
    }
    if req.System != "" { // system extracted from messages[]
        t.Fatal("OpenAI system should be extracted to Request.System")
    }
    // re-encode
    encoded, err := Encode(req)
    if err != nil {
        t.Fatal(err)
    }
    // encoded should be valid JSON, possibly reordered
    var parsed map[string]json.RawMessage
    if err := json.Unmarshal(encoded, &parsed); err != nil {
        t.Fatal("encode produced invalid JSON")
    }
}
```

- [ ] **Step 2: Run the test, confirm it fails**

- [ ] **Step 3: Implement `openai.go`** — decode/encode for OpenAI format:
  - `decodeOpenAI(raw)`: parse `chat/completions` format, extract system from messages[]
  - `encodeOpenAI(req)`: reconstruct chat completions format, merge System back into messages

- [ ] **Step 4: Implement `anthropic.go`** — decode/encode for Anthropic format:
  - `decodeAnthropic(raw)`: parse `messages` API format, system from top-level field
  - `encodeAnthropic(req)`: reconstruct Anthropic format, system back to top-level

- [ ] **Step 5: Implement `adapter.go`** — dispatch functions:

```go
func Decode(provider string, raw []byte) (*types.Request, error)
func Encode(req *types.Request) ([]byte, error)
```

- [ ] **Step 6: Run tests, confirm they pass**

- [ ] **Step 7: Test Anthropic round-trip, add edge cases** (empty messages, tool calls)

- [ ] **Step 8: Commit** `internal/adapter/`

---

### Task 4: Cache — Radix Tree

**Files:**
- Create: `internal/cache/radix_tree.go`
- Test: `internal/cache/radix_tree_test.go`

**Dependencies:** none (pure data structure, only uses Go builtins)

- [ ] **Step 1: Write the failing test** — insert, lookup exact match, LCP, TTL eviction

```go
func TestRadixTreeLCP(t *testing.T) {
    tree := New()
    tree.Insert([]byte("openai::{\"model\":\"gpt-4\""), "ses_001", 1, time.Now())
    tree.Insert([]byte("openai::{\"model\":\"gpt-4\",\"temperature"), "ses_002", 1, time.Now())

    // exact match
    val, depth, ok := tree.Lookup([]byte("openai::{\"model\":\"gpt-4\""))
    if !ok || val != "ses_001" {
        t.Fatal("exact match failed")
    }

    // LCP > threshold
    candidates, matchLen := tree.LCP([]byte("openai::{\"model\":\"gpt-4\",\"temperature\":0.7"))
    if matchLen < 10 || len(candidates) == 0 {
        t.Fatal("LCP should match the shorter prefix")
    }
}
```

- [ ] **Step 2: Run test, confirm it fails**

- [ ] **Step 3: Implement `radix_tree.go`** — pure Go Radix Tree (no external deps):

Core interface:
```go
type RadixTree struct { /* private */ }

func New() *RadixTree
func (t *RadixTree) Insert(key []byte, sessionID string, turnNumber int, now time.Time)
func (t *RadixTree) Lookup(key []byte) (sessionID string, turnNumber int, ok bool)
func (t *RadixTree) LCP(key []byte) (candidates []Leaf, matchLen int)
func (t *RadixTree) RemoveExpired(ttl time.Duration, now time.Time) int // returns removed count
func (t *RadixTree) Len() int
```

Node structure: `prefix []byte`, `children` map of first-byte → node, `leaf` pointer for terminal values. Standard compressed radix tree (PATRICIA).

- [ ] **Step 4: Run tests, confirm they pass**

- [ ] **Step 5: Add TTL tests** — insert with old timestamp, call RemoveExpired, verify removal

- [ ] **Step 6: Commit** `internal/cache/`

---

### Task 5: Attribution — three-stage session matching

**Files:**
- Create: `internal/attrib/attrib.go`
- Create: `internal/attrib/ngram.go`
- Test: `internal/attrib/attrib_test.go`

**Dependencies:** Task 1 (types), Task 2 (storage), Task 4 (cache)

- [ ] **Step 1: Write the failing test for n-gram similarity**

```go
func Test5GramSimilarity(t *testing.T) {
    a := "今天是2026-07-23，请帮我写代码"
    b := "今天是2026-07-24，请帮我写代码"
    sim := NGramSimilarity(a, b, 5)
    if sim < 0.8 {
        t.Fatalf("expected >= 0.8, got %f", sim)
    }

    c := "完全不同的内容"
    sim = NGramSimilarity(a, c, 5)
    if sim >= 0.5 {
        t.Fatalf("expected < 0.5, got %f", sim)
    }
}
```

- [ ] **Step 2: Implement `ngram.go`** — char-level n-gram set, Jaccard:

```go
func NGramSimilarity(a, b string, n int) float64 {
    // extract n-gram sets from both strings
    // return |intersection| / |union|
}
```

- [ ] **Step 3: Write the failing test for full attribution**

```go
func TestThreeStageAttribution(t *testing.T) {
    // Setup: create a session with 2 turns
    // Stage 1 test: same system+tools+history, new user message -> same session
    // Stage 2 test: tools reordered, same content -> same session
    // Stage 3 test: dynamic content change -> same session (n-gram match)
    // New session test: completely different content -> new session
}
```

Design the test cases to cover all rows from the comparison table in the spec.

- [ ] **Step 4: Implement `attrib.go`**

```go
type Attributor struct {
    tree     *cache.RadixTree
    blobs    *storage.BlobStore
    threshold int  // minimum LCP length for stage 1 (default 200)
    similarity float64  // n-gram threshold (default 0.80)
}

func (a *Attributor) Attribute(req *types.Request) (sessionID string, turnNumber int, isNew bool, diffType string, err error)
```

Internal implementation of the three stages:

**Stage 1**: Serialize `req` to bytes using a canonical serializer. Look up LCP in Radix Tree. If match_len < 200, create new session.

**Stage 2**: Parse the request object. Compute content-set hashes. Compare with candidate session's previous turn (load from blob storage).

**Stage 3**: Apply n-gram on the mismatched segment.

- [ ] **Step 5: Run tests, confirm they pass**

- [ ] **Step 6: Commit** `internal/attrib/`

---

### Task 6: Diff engine

**Files:**
- Create: `internal/diff/diff.go`
- Test: `internal/diff/diff_test.go`

**Dependencies:** Task 2 (storage, for loading blobs)

- [ ] **Step 1: Write the failing test**

```go
func TestDiffGeneration(t *testing.T) {
    prev := `{"model":"gpt-4","tools":[{"name":"write_file"},{"name":"read_file"}],"messages":[]}`
    curr := `{"model":"gpt-4","tools":[{"name":"read_file"},{"name":"write_file"}],"messages":[]}`

    result := GenerateDiff([]byte(prev), []byte(curr))
    if result.DiffType != "tools_order_changed" {
        t.Fatalf("expected tools_order_changed, got %s", result.DiffType)
    }
    if len(result.Hunks) == 0 {
        t.Fatal("expected diff hunks")
    }
}
```

- [ ] **Step 2: Add test cases for each diff type** — structure_order, tools_order, message_content, whitespace, model, parameter, dynamic_content

- [ ] **Step 3: Install dependency**

```bash
go get github.com/sergi/go-diff
```

- [ ] **Step 4: Implement `diff.go`**

```go
type DiffResult struct {
    DiffType string   // classified diff type
    Hunks    []string // unified diff hunks (text)
    Raw      string   // full unified diff output
    Stats    DiffStats
}

type DiffStats struct {
    Insertions int
    Deletions  int
    Lines      int
}

func GenerateDiff(prev, curr []byte) *DiffResult {
    // 1. Use sergi/go-diff to generate unified diff
    // 2. Classify diff type by analyzing hunk content + JSON path extraction
    // 3. Return result
}
```

Diff type classification algorithm:
1. Parse both `prev` and `curr` as JSON (using `json.Unmarshal` into `map[string]json.RawMessage`)
2. Identify which top-level JSON keys changed by analyzing the diff hunks
3. For changes within `messages` or `tools` arrays, drill into the array diff to distinguish order-only from content changes
4. For single-field diffs, check if content matches timestamp/UUID patterns (dynamic_content)
5. Check if diff is whitespace-only by normalizing both inputs and re-diffing

- [ ] **Step 5: Run tests, confirm they pass**

- [ ] **Step 6: Commit** `internal/diff/`

---

### Task 7: Optimizer

**Files:**
- Create: `internal/optimizer/optimizer.go`
- Test: `internal/optimizer/optimizer_test.go`

**Dependencies:** Task 1 (types), Task 2 (storage)

- [ ] **Step 1: Write the failing test**

```go
func TestOptimizerStructureMapping(t *testing.T) {
    baseline := &types.Request{
        Model: "gpt-4",
        System: "You are helpful",
        Messages: []types.Message{{Role: "user", Content: "Hello"}},
        Params: []types.Param{{Key: "temperature", Value: json.RawMessage(`0.7`)}},
    }

    current := &types.Request{
        Messages: []types.Message{{Role: "user", Content: "World"}},
        System: "You are helpful",
        Model: "gpt-4",
        Params: []types.Param{{Key: "max_tokens", Value: json.RawMessage(`100`)}, {Key: "temperature", Value: json.RawMessage(`0.7`)}},
    }

    opt := NewOptimizer()
    result := opt.Optimize(current, baseline)

    // top-level field order should match baseline (model, system, messages, params)
    // but params content unchanged (max_tokens preserved)
}
```

- [ ] **Step 2: Add test for cold-start fallback** (no baseline → lexicographic order)

- [ ] **Step 3: Add test for dynamic content append** (message content changed → append new user message)

- [ ] **Step 4: Implement `optimizer.go`**

```go
type Optimizer struct{}

func NewOptimizer() *Optimizer

func (o *Optimizer) Optimize(current *types.Request, baseline *types.Request) *types.Request
func (o *Optimizer) ColdStart(current *types.Request) *types.Request
```

Optimization algorithm:
1. **Structure mapping**: Reorder `current`'s top-level fields to match `baseline`'s order. `[]Param` reordered to match baseline's param key order.
2. **Tool deterministic reorder**: Sort `current.Tools` by `name` lexicographically
3. **Dynamic content append**: If `current.Messages` content differs from `baseline.Messages` at the same position, append a new user message with the changed content. Never overwrite existing messages.
4. **ColdStart fallback**: Sort top-level field names lexicographically, sort tools by name, don't touch messages content.

- [ ] **Step 5: Run tests, confirm they pass**

- [ ] **Step 6: Commit** `internal/optimizer/`

---

### Task 8: Server — proxy pipeline

**Files:**
- Create: `internal/server/proxy.go`
- Create: `internal/server/streaming.go`
- Create: `internal/server/handler.go`
- Test: `internal/server/proxy_test.go`

**Dependencies:** Tasks 1-7

- [ ] **Step 1: Write integration test scaffolding** — mock upstream server that returns known responses

```go
func TestProxyPipeline(t *testing.T) {
    // Start a mock upstream server
    upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.Write([]byte(`{"id":"cmpl-xxx","usage":{"prompt_tokens":100,"cached_tokens":0}}`))
    }))
    defer upstream.Close()

    // Start proxy with mock upstream
    proxy := NewProxy(ProxyConfig{
        UpstreamURL: upstream.URL,
        // ...
    })

    // Send a request through the proxy
    resp, err := http.Post(proxy.URL(), "application/json", strings.NewReader(`...`))
    // Verify response is as expected
}
```

- [ ] **Step 2: Add test for streaming passthrough** — SSE chunked response, verify client receives all chunks byte-for-byte identical

- [ ] **Step 3: Implement `proxy.go`** — request pipeline orchestrator:

```go
type Proxy struct {
    adapter    *adapter.Adapter
    attributor *attrib.Attributor
    tree       *cache.RadixTree
    blobs      *storage.BlobStore
    sqlite     *storage.SQLiteStore
    diff       *diff.Engine
    optimizer  *optimizer.Optimizer
    config     ProxyConfig
}

type ProxyConfig struct {
    UpstreamURL string
    APIKey      string
    TTL         time.Duration
    EnableOptimizer bool
}

func (p *Proxy) HandleRequest(w http.ResponseWriter, r *http.Request) {
    // 1. Read request body, store raw bytes
    // 2. Decode to internal format
    // 3. Attribute to session (three stages)
    // 4. Simulate cache (LCP match)
    // 5. If optimizer enabled: generate optimized request, store both raw+optimized
    // 6. Forward to upstream (raw or optimized based on config)
    // 7. Handle response (streaming or non-streaming)
    // 8. Backfill cache_hit from response, persist turn
    // 9. Generate diff between this turn and previous turn
}
```

- [ ] **Step 4: Implement `streaming.go`** — SSE passthrough:

```go
func RelayStream(ctx context.Context, upstream io.ReadCloser, client io.Writer, buffer *bytes.Buffer) error {
    // 1. Read SSE events from upstream
    // 2. Write each chunk to client (immediate passthrough)
    // 3. Write same chunk to buffer (parallel accumulation)
    // 4. On stream end, return full buffered response
    // 5. On error, close client connection
}
```

Key detail: use `io.TeeReader` or manual copy loop — write to client and buffer in the same read cycle. No extra buffering delay.

- [ ] **Step 5: Implement `handler.go`** — HTTP route setup:

```go
func NewHandler(proxy *Proxy, dashboard *Dashboard) http.Handler {
    mux := http.NewServeMux()
    mux.HandleFunc("/v1/chat/completions", proxy.HandleRequest)  // OpenAI
    mux.HandleFunc("/v1/messages", proxy.HandleRequest)          // Anthropic
    mux.HandleFunc("/dashboard", dashboard.ServeHTTP)
    mux.HandleFunc("/api/", dashboard.ServeAPI)
    mux.HandleFunc("/health", healthHandler)
    return mux
}
```

- [ ] **Step 6: Run tests, confirm they pass**

- [ ] **Step 7: Commit** `internal/server/`

---

### Task 9: Dashboard — minimal Web UI

**Files:**
- Create: `internal/server/dashboard.go`
- Create: `web/dashboard/index.html`
- Create: `web/dashboard/app.js`
- Create: `web/dashboard/style.css`

**Dependencies:** Task 2 (storage), Task 8 (server routes)

- [ ] **Step 1: Implement Dashboard API handlers in `dashboard.go`**

```go
func (d *Dashboard) ServeAPI(w http.ResponseWriter, r *http.Request)
```

Routes:
- `GET /api/sessions` — list sessions from SQLite (LIMIT 50, ordered by updated_at DESC)
- `GET /api/sessions/{id}` — session detail with turn list
- `GET /api/turns/{id}/diff` — load two blobs (prev raw, curr raw), run diff engine, return diff result as JSON

Response format for `/api/sessions`:
```json
{
    "sessions": [
        {
            "id": "ses_abc123",
            "provider": "openai",
            "model": "gpt-4o",
            "turn_count": 12,
            "cache_hits": 8,
            "cache_misses": 4,
            "hit_rate": 0.67,
            "updated_at": "2026-07-23T14:32:05Z"
        }
    ]
}
```

- [ ] **Step 2: Implement `index.html`** — minimal single-page layout:

```
┌──────────────────────────────────────────────────┐
│  Chiral-Recall Dashboard       [provider filter] │
├────────────────────┬─────────────────────────────┤
│                    │                             │
│  Session List      │  Turn Timeline + Diff View  │
│                    │                             │
│  ses_abc123        │  Turn #12 (MISS) ──── diff  │
│  gpt-4o | 12 turns │  Turn #11 (HIT)            │
│  67% hit rate      │  Turn #10 (MISS) ──── diff  │
│                    │  Turn #9  (HIT)             │
│  ses_def456        │                             │
│  claude-3 | 8 turns │  Diff Viewer:               │
│  50% hit rate      │  ┌─────────────────┐       │
│                    │  │ @@ -1,6 +1,6 @@  │       │
│  ...               │  │ - "tools": [...] │       │
│                    │  │ + "tools": [...] │       │
│                    │  └─────────────────┘       │
└────────────────────┴─────────────────────────────┘
```

- [ ] **Step 3: Implement `app.js`** — fetch sessions on load, render list; click session → fetch turns; click turn → fetch diff; render diff with side-by-side

- [ ] **Step 4: Implement `style.css`** — minimal, functional, loads in <5s without framework

- [ ] **Step 5: Wire up `embed` in dashboard.go** — embed the static files, serve at `/dashboard`

```go
//go:embed dashboard/*.html dashboard/*.js dashboard/*.css
var dashboardFS embed.FS
```

- [ ] **Step 6: Test manually** — start proxy, open `http://localhost:9000/dashboard`

- [ ] **Step 7: Commit** `internal/server/dashboard.go`, `web/dashboard/`

---

### Task 10: Entry point + Docker

**Files:**
- Create: `cmd/proxy/main.go`
- Create: `Dockerfile`

**Dependencies:** All tasks above

- [ ] **Step 1: Implement `main.go`**

```go
func main() {
    // 1. Load config from env vars (with defaults)
    // 2. Initialize storage (SQLite + blob store)
    // 3. Initialize cache (Radix Tree)
    // 4. Initialize adapter, attributor, diff engine, optimizer
    // 5. Initialize proxy with pipeline
    // 6. Initialize dashboard
    // 7. Create HTTP handler, start server
    // 8. Start background TTL cleanup goroutine
    // 9. Graceful shutdown on SIGINT/SIGTERM
}
```

Config struct:
```go
type Config struct {
    Provider    string
    UpstreamURL string
    APIKey      string
    Port        int           // default 9000
    DataDir     string        // default /data
    TTLSeconds  int           // default 300
    SimilarityThreshold float64 // default 0.80
    EnableOptimizer bool
}
```

- [ ] **Step 2: TTL cleanup goroutine** — every 30s, call `tree.RemoveExpired(ttl, time.Now())`, log count

- [ ] **Step 3: Graceful shutdown** — `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`, `http.Server.Shutdown(ctx)`

- [ ] **Step 4: Implement `Dockerfile`**

```dockerfile
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /chiral-recall ./cmd/proxy

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /chiral-recall /usr/local/bin/
EXPOSE 9000
ENTRYPOINT ["chiral-recall"]
```

- [ ] **Step 5: Verify build** — `go build ./cmd/proxy` succeeds

- [ ] **Step 6: Commit** `cmd/proxy/main.go`, `Dockerfile`

---

### Task 11: Integration — pipeline smoke test

**Files:** (test-only, no new production code)

- [ ] **Step 1: Write E2E test** — start proxy + mock upstream, send a known OpenAI request, verify:
  - Response bytes match upstream (passthrough correctness)
  - Session created in SQLite
  - Blob saved to filesystem
  - Turn recorded with cache_hit populated

- [ ] **Step 2: Write streaming E2E test** — mock SSE upstream, verify:
  - Client receives all chunks in order
  - Full response correctly accumulated in blob
  - Streaming overhead is negligible (single read → dual write pattern)

- [ ] **Step 3: Run `go vet ./...` and `go test ./...`** — all tests pass

- [ ] **Step 4: Commit** (test files)

---

## Self-Review Checklist

### Spec coverage
| Spec section | Covered by task |
|---|---|
| Internal standard format | Task 1 (types), Task 3 (adapter) |
| Multi-provider adapter | Task 3 |
| Radix Tree LCP matching | Task 4 |
| Three-stage session attribution | Task 5 |
| Git diff engine + type classification | Task 6 |
| Deterministic optimizer | Task 7 |
| Storage (SQLite + blob) | Task 2 |
| Streaming passthrough | Task 8 |
| Minimal Dashboard | Task 9 |
| Docker + deployment | Task 10 |

### Placeholder check
- No TBD, TODO, or incomplete sections in the plan
- All file paths are explicit
- All struct/method signatures are concrete

### Type consistency
- `internal/types.Request` used throughout — adapter output, attribution input, optimizer input/output
- `internal/cache.RadixTree` used by attributor and TTL goroutine
- `internal/storage.BlobStore` and `internal/storage.SQLiteStore` shared by proxy, dashboard, and attributor
- `internal/diff.DiffResult` returned by diff engine, used by dashboard API
