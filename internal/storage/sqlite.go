package storage

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/ChenXu233/Chiral-Recall/internal/cacheunit"
	"github.com/ChenXu233/Chiral-Recall/internal/clientid"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// SQLiteStore provides SQLite-backed metadata storage for sessions and turns.
type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore opens (or creates) a SQLite database at path and auto-migrates the schema.
// Use ":memory:" for in-memory testing.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// One connection keeps in-memory databases consistent and removes SQLite
	// write-lock contention from concurrent async backfills.
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	memory := strings.HasPrefix(path, ":memory:") || strings.Contains(path, "mode=memory")
	if !memory {
		if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
			db.Close()
			return nil, fmt.Errorf("enable WAL: %w", err)
		}
		if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
			db.Close()
			return nil, fmt.Errorf("set busy timeout: %w", err)
		}
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}

	s := &SQLiteStore{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

// Close closes the underlying database connection.
func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

// migrate creates the schema tables and adds columns introduced after v0.2.
func (s *SQLiteStore) migrate() error {
	sessions := `CREATE TABLE IF NOT EXISTS sessions (
		id TEXT PRIMARY KEY,
		provider TEXT NOT NULL,
		model TEXT NOT NULL,
		turn_count INTEGER DEFAULT 0,
		cache_hits INTEGER DEFAULT 0,
		cache_misses INTEGER DEFAULT 0,
		cache_unknown INTEGER DEFAULT 0,
		client_quality TEXT DEFAULT 'absent',
		client_aliases INTEGER DEFAULT 0,
		client_conflicts INTEGER DEFAULT 0,
		input_tokens INTEGER DEFAULT 0,
		output_tokens INTEGER DEFAULT 0,
		cached_input_tokens INTEGER DEFAULT 0,
		cache_creation_input_tokens INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);`
	turns := `CREATE TABLE IF NOT EXISTS turns (
		id TEXT PRIMARY KEY,
		session_id TEXT NOT NULL REFERENCES sessions(id),
		turn_number INTEGER NOT NULL,
		timestamp DATETIME DEFAULT CURRENT_TIMESTAMP,
		cache_hit BOOLEAN,
		simulated_hit BOOLEAN NOT NULL DEFAULT 0,
		predicted_hit_tokens INTEGER DEFAULT 0,
		predicted_unit_id TEXT,
		predicted_unit_kind TEXT,
		optimizer_mode TEXT,
		optimizer_reason TEXT,
		diff_type TEXT,
		prompt_diff_kind TEXT,
		cache_reason TEXT,
		provider_cache_miss_reason TEXT,
		identity_injection TEXT,
		response_message_id TEXT,
		input_tokens INTEGER,
		output_tokens INTEGER,
		cached_input_tokens INTEGER,
		cache_creation_input_tokens INTEGER
	);`
	requests := `CREATE TABLE IF NOT EXISTS requests (
		request_id TEXT PRIMARY KEY,
		session_id TEXT NOT NULL,
		parent_id TEXT,
		branch_id TEXT NOT NULL,
		turn_number INTEGER NOT NULL,
		prompt_hash TEXT NOT NULL,
		prompt_tokens INTEGER DEFAULT 0,
		cache_hit_tokens INTEGER DEFAULT 0,
		output_tokens INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);`
	sessionAliases := `CREATE TABLE IF NOT EXISTS session_aliases (
		alias_hash TEXT PRIMARY KEY,
		session_id TEXT NOT NULL,
		first_seen DATETIME,
		last_seen DATETIME,
		sightings INTEGER DEFAULT 1,
		conflicts INTEGER DEFAULT 0
	);`
	cacheUnits := `CREATE TABLE IF NOT EXISTS cache_units (
		unit_id TEXT PRIMARY KEY,
		session_id TEXT,
		provider TEXT NOT NULL,
		model TEXT NOT NULL,
		kind TEXT NOT NULL,
		token_len INTEGER NOT NULL,
		bytes BLOB NOT NULL,
		created_at DATETIME,
		expires_at DATETIME,
		confidence TEXT
	);`
	for _, stmt := range []string{sessions, turns, requests, sessionAliases, cacheUnits} {
		if _, err := s.db.Exec(stmt); err != nil {
			return err
		}
	}

	// Columns added after the original schema. ALTER TABLE is idempotent via
	// the PRAGMA check so existing data directories upgrade in place.
	sessionColumns := [][3]string{
		{"sessions", "cache_unknown", "INTEGER DEFAULT 0"},
		{"sessions", "client_quality", "TEXT DEFAULT 'absent'"},
		{"sessions", "client_aliases", "INTEGER DEFAULT 0"},
		{"sessions", "client_conflicts", "INTEGER DEFAULT 0"},
		{"sessions", "input_tokens", "INTEGER DEFAULT 0"},
		{"sessions", "output_tokens", "INTEGER DEFAULT 0"},
		{"sessions", "cached_input_tokens", "INTEGER DEFAULT 0"},
		{"sessions", "cache_creation_input_tokens", "INTEGER DEFAULT 0"},
	}
	for _, col := range sessionColumns {
		if err := s.addColumnIfMissing(col[0], col[1], col[2]); err != nil {
			return err
		}
	}
	if err := s.addColumnIfMissing("turns", "cache_creation_input_tokens", "INTEGER"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("turns", "predicted_hit_tokens", "INTEGER DEFAULT 0"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("turns", "predicted_unit_id", "TEXT"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("turns", "predicted_unit_kind", "TEXT"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("turns", "optimizer_mode", "TEXT"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("turns", "optimizer_reason", "TEXT"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("turns", "prompt_diff_kind", "TEXT"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("turns", "cache_reason", "TEXT"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("turns", "provider_cache_miss_reason", "TEXT"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("turns", "identity_injection", "TEXT"); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("turns", "response_message_id", "TEXT"); err != nil {
		return err
	}

	for _, stmt := range []string{
		`CREATE INDEX IF NOT EXISTS idx_sessions_updated ON sessions(updated_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_turns_session ON turns(session_id, turn_number);`,
		`CREATE INDEX IF NOT EXISTS idx_requests_session ON requests(session_id, turn_number);`,
		`CREATE INDEX IF NOT EXISTS idx_requests_parent ON requests(parent_id);`,
		`CREATE INDEX IF NOT EXISTS idx_cache_units_lookup ON cache_units(provider, model, expires_at);`,
		`CREATE INDEX IF NOT EXISTS idx_session_aliases_session ON session_aliases(session_id);`,
	} {
		if _, err := s.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) addColumnIfMissing(table, column, ddl string) error {
	rows, err := s.db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if found {
		return nil
	}
	_, err = s.db.Exec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + ddl)
	return err
}

// CreateSession inserts a new session row. An existing row is left untouched
// so a session that survives a tree TTL eviction can be reused.
func (s *SQLiteStore) CreateSession(session *types.Session) error {
	now := time.Now()
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO sessions
		 (id, provider, model, turn_count, cache_hits, cache_misses, cache_unknown,
		  client_quality, client_aliases, client_conflicts,
		  input_tokens, output_tokens, cached_input_tokens, cache_creation_input_tokens,
		  created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		session.ID, session.Provider, session.Model,
		session.TurnCount, session.CacheHits, session.CacheMisses, session.CacheUnknown,
		session.ClientQuality, session.ClientAliases, session.ClientConflicts,
		session.InputTokens, session.OutputTokens, session.CachedInputTokens, session.CacheCreationInputTokens,
		now, now,
	)
	return err
}

// CountSessions returns the number of recorded sessions.
func (s *SQLiteStore) CountSessions() (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&count)
	return count, err
}

// GetSession retrieves a session by ID.
func (s *SQLiteStore) GetSession(id string) (*types.Session, error) {
	row := s.db.QueryRow(
		`SELECT id, provider, model, turn_count, cache_hits, cache_misses, cache_unknown,
		        client_quality, client_aliases, client_conflicts,
		        input_tokens, output_tokens, cached_input_tokens, cache_creation_input_tokens,
		        created_at, updated_at
		 FROM sessions WHERE id = ?`, id,
	)
	session := &types.Session{}
	err := row.Scan(
		&session.ID, &session.Provider, &session.Model,
		&session.TurnCount, &session.CacheHits, &session.CacheMisses, &session.CacheUnknown,
		&session.ClientQuality, &session.ClientAliases, &session.ClientConflicts,
		&session.InputTokens, &session.OutputTokens, &session.CachedInputTokens, &session.CacheCreationInputTokens,
		&session.CreatedAt, &session.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return session, nil
}

// ListSessions returns sessions ordered by updated_at descending with pagination.
func (s *SQLiteStore) ListSessions(limit, offset int) ([]*types.Session, error) {
	rows, err := s.db.Query(
		`SELECT id, provider, model, turn_count, cache_hits, cache_misses, cache_unknown,
		        client_quality, client_aliases, client_conflicts,
		        input_tokens, output_tokens, cached_input_tokens, cache_creation_input_tokens,
		        created_at, updated_at
		 FROM sessions ORDER BY updated_at DESC LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []*types.Session
	for rows.Next() {
		session := &types.Session{}
		if err := rows.Scan(
			&session.ID, &session.Provider, &session.Model,
			&session.TurnCount, &session.CacheHits, &session.CacheMisses, &session.CacheUnknown,
			&session.ClientQuality, &session.ClientAliases, &session.ClientConflicts,
			&session.InputTokens, &session.OutputTokens, &session.CachedInputTokens, &session.CacheCreationInputTokens,
			&session.CreatedAt, &session.UpdatedAt,
		); err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

// GetAlias returns the session an alias hash currently points at and how many
// conflicts that alias has seen.
func (s *SQLiteStore) GetAlias(aliasHash string) (string, int, error) {
	var sessionID string
	var conflicts int
	err := s.db.QueryRow(
		`SELECT session_id, conflicts FROM session_aliases WHERE alias_hash = ?`, aliasHash,
	).Scan(&sessionID, &conflicts)
	return sessionID, conflicts, err
}

// ObserveAlias records one client-alias sighting for a session and refreshes
// the session's alias quality counters. Raw alias values are never stored.
func (s *SQLiteStore) ObserveAlias(aliasHash, sessionID string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var mappedID string
	var conflicts int
	err = tx.QueryRow(
		`SELECT session_id, conflicts FROM session_aliases WHERE alias_hash = ?`, aliasHash,
	).Scan(&mappedID, &conflicts)
	switch {
	case err == sql.ErrNoRows:
		if _, err := tx.Exec(
			`INSERT INTO session_aliases (alias_hash, session_id, first_seen, last_seen, sightings, conflicts)
			 VALUES (?, ?, ?, ?, 1, 0)`,
			aliasHash, sessionID, now, now,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(
			`UPDATE sessions SET client_aliases = client_aliases + 1 WHERE id = ?`, sessionID,
		); err != nil {
			return err
		}
	case err != nil:
		return err
	case mappedID == sessionID:
		if _, err := tx.Exec(
			`UPDATE session_aliases SET last_seen = ?, sightings = sightings + 1 WHERE alias_hash = ?`,
			now, aliasHash,
		); err != nil {
			return err
		}
	default:
		// The client reused an alias that belongs to another session. Keep the
		// original mapping and count the conflict; the attributed session is the
		// one whose quality is degraded.
		if _, err := tx.Exec(
			`UPDATE session_aliases SET last_seen = ?, conflicts = conflicts + 1 WHERE alias_hash = ?`,
			now, aliasHash,
		); err != nil {
			return err
		}
	}

	var aliases, aliasConflicts int
	if err := tx.QueryRow(
		`SELECT client_aliases FROM sessions WHERE id = ?`, sessionID,
	).Scan(&aliases); err != nil {
		return err
	}
	if err := tx.QueryRow(
		`SELECT conflicts FROM session_aliases WHERE alias_hash = ?`, aliasHash,
	).Scan(&aliasConflicts); err != nil {
		return err
	}
	quality := clientid.DeriveQuality(aliases, aliasConflicts)
	if _, err := tx.Exec(
		`UPDATE sessions SET client_conflicts = ?, client_quality = ? WHERE id = ?`,
		aliasConflicts, quality, sessionID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// AppendTurn inserts a new turn and atomically updates the parent session's
// counters. CacheHit == nil means usage was unavailable (for example a
// streaming response without an include_usage chunk) and is counted as unknown.
func (s *SQLiteStore) AppendTurn(turn *types.Turn) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := time.Now()
	var inputTokens, outputTokens, cachedInputTokens, cacheCreationInputTokens sql.NullInt64
	if turn.TokenUsage != nil {
		inputTokens = sql.NullInt64{Int64: int64(turn.TokenUsage.InputTokens), Valid: true}
		outputTokens = sql.NullInt64{Int64: int64(turn.TokenUsage.OutputTokens), Valid: true}
		cachedInputTokens = sql.NullInt64{Int64: int64(turn.TokenUsage.CachedInputTokens), Valid: true}
		cacheCreationInputTokens = sql.NullInt64{Int64: int64(turn.TokenUsage.CacheCreationInputTokens), Valid: true}
	}

	_, err = tx.Exec(
		`INSERT INTO turns (id, session_id, turn_number, timestamp, cache_hit, simulated_hit,
		                   predicted_hit_tokens, predicted_unit_id, predicted_unit_kind,
		                   optimizer_mode, optimizer_reason, diff_type,
		                   prompt_diff_kind, cache_reason, provider_cache_miss_reason,
		                   identity_injection, response_message_id,
		                   input_tokens, output_tokens, cached_input_tokens, cache_creation_input_tokens)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		turn.ID, turn.SessionID, turn.TurnNumber, now, turn.CacheHit, turn.SimulatedHit,
		turn.PredictedHitTokens, turn.PredictedUnitID, turn.PredictedUnitKind,
		turn.OptimizerMode, turn.OptimizerReason, turn.DiffType,
		turn.PromptDiffKind, turn.CacheReason, turn.ProviderCacheMissReason,
		turn.IdentityInjection, turn.ResponseID,
		inputTokens, outputTokens, cachedInputTokens, cacheCreationInputTokens,
	)
	if err != nil {
		return err
	}

	hitInc, missInc, unknownInc := 0, 0, 0
	if turn.CacheHit != nil {
		if *turn.CacheHit {
			hitInc = 1
		} else {
			missInc = 1
		}
	} else {
		unknownInc = 1
	}
	var in, out, cached, created int
	if turn.TokenUsage != nil {
		in = turn.TokenUsage.InputTokens
		out = turn.TokenUsage.OutputTokens
		cached = turn.TokenUsage.CachedInputTokens
		created = turn.TokenUsage.CacheCreationInputTokens
	}

	_, err = tx.Exec(
		`UPDATE sessions SET
		   turn_count = turn_count + 1,
		   cache_hits = cache_hits + ?,
		   cache_misses = cache_misses + ?,
		   cache_unknown = cache_unknown + ?,
		   input_tokens = input_tokens + ?,
		   output_tokens = output_tokens + ?,
		   cached_input_tokens = cached_input_tokens + ?,
		   cache_creation_input_tokens = cache_creation_input_tokens + ?,
		   updated_at = ?
		 WHERE id = ?`,
		hitInc, missInc, unknownInc, in, out, cached, created, now, turn.SessionID,
	)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// GetSessionTurns retrieves all turns for a session, ordered by turn_number.
func (s *SQLiteStore) GetSessionTurns(sessionID string) ([]*types.Turn, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, turn_number, timestamp, cache_hit, simulated_hit,
		        predicted_hit_tokens, predicted_unit_id, predicted_unit_kind,
		        optimizer_mode, optimizer_reason, diff_type,
		        prompt_diff_kind, cache_reason, provider_cache_miss_reason,
		        identity_injection, response_message_id,
		        input_tokens, output_tokens, cached_input_tokens, cache_creation_input_tokens
		 FROM turns WHERE session_id = ? ORDER BY turn_number ASC`, sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var turns []*types.Turn
	for rows.Next() {
		t := &types.Turn{}
		var cacheHit sql.NullBool
		var inputTokens, outputTokens, cachedInputTokens, cacheCreationInputTokens sql.NullInt64
		if err := rows.Scan(
			&t.ID, &t.SessionID, &t.TurnNumber, &t.Timestamp,
			&cacheHit, &t.SimulatedHit, &t.PredictedHitTokens,
			&t.PredictedUnitID, &t.PredictedUnitKind,
			&t.OptimizerMode, &t.OptimizerReason, &t.DiffType,
			&t.PromptDiffKind, &t.CacheReason, &t.ProviderCacheMissReason,
			&t.IdentityInjection, &t.ResponseID,
			&inputTokens, &outputTokens, &cachedInputTokens, &cacheCreationInputTokens,
		); err != nil {
			return nil, err
		}
		if cacheHit.Valid {
			t.CacheHit = &cacheHit.Bool
		}
		if inputTokens.Valid || outputTokens.Valid || cachedInputTokens.Valid || cacheCreationInputTokens.Valid {
			t.TokenUsage = &types.Usage{
				InputTokens:              int(inputTokens.Int64),
				OutputTokens:             int(outputTokens.Int64),
				CachedInputTokens:        int(cachedInputTokens.Int64),
				CacheCreationInputTokens: int(cacheCreationInputTokens.Int64),
			}
		}
		turns = append(turns, t)
	}
	return turns, rows.Err()
}

// GetTurn retrieves one turn by its ID (sessionID_turnNumber).
func (s *SQLiteStore) GetTurn(turnID string) (*types.Turn, error) {
	row := s.db.QueryRow(
		`SELECT id, session_id, turn_number, timestamp, cache_hit, simulated_hit,
		        predicted_hit_tokens, predicted_unit_id, predicted_unit_kind,
		        optimizer_mode, optimizer_reason, diff_type,
		        prompt_diff_kind, cache_reason, provider_cache_miss_reason,
		        identity_injection, response_message_id,
		        input_tokens, output_tokens, cached_input_tokens, cache_creation_input_tokens
		 FROM turns WHERE id = ?`, turnID,
	)
	t := &types.Turn{}
	var cacheHit sql.NullBool
	var inputTokens, outputTokens, cachedInputTokens, cacheCreationInputTokens sql.NullInt64
	if err := row.Scan(
		&t.ID, &t.SessionID, &t.TurnNumber, &t.Timestamp,
		&cacheHit, &t.SimulatedHit, &t.PredictedHitTokens,
		&t.PredictedUnitID, &t.PredictedUnitKind,
		&t.OptimizerMode, &t.OptimizerReason, &t.DiffType,
		&t.PromptDiffKind, &t.CacheReason, &t.ProviderCacheMissReason,
		&t.IdentityInjection, &t.ResponseID,
		&inputTokens, &outputTokens, &cachedInputTokens, &cacheCreationInputTokens,
	); err != nil {
		return nil, err
	}
	if cacheHit.Valid {
		t.CacheHit = &cacheHit.Bool
	}
	if inputTokens.Valid || outputTokens.Valid || cachedInputTokens.Valid || cacheCreationInputTokens.Valid {
		t.TokenUsage = &types.Usage{
			InputTokens:              int(inputTokens.Int64),
			OutputTokens:             int(outputTokens.Int64),
			CachedInputTokens:        int(cachedInputTokens.Int64),
			CacheCreationInputTokens: int(cacheCreationInputTokens.Int64),
		}
	}
	return t, nil
}

// UpdateTurnCacheHit updates the cache_hit flag and token usage for a turn.
func (s *SQLiteStore) UpdateTurnCacheHit(turnID string, hit bool, tokenUsage *types.Usage) error {
	var inputTokens, outputTokens, cachedInputTokens, cacheCreationInputTokens sql.NullInt64
	if tokenUsage != nil {
		inputTokens = sql.NullInt64{Int64: int64(tokenUsage.InputTokens), Valid: true}
		outputTokens = sql.NullInt64{Int64: int64(tokenUsage.OutputTokens), Valid: true}
		cachedInputTokens = sql.NullInt64{Int64: int64(tokenUsage.CachedInputTokens), Valid: true}
		cacheCreationInputTokens = sql.NullInt64{Int64: int64(tokenUsage.CacheCreationInputTokens), Valid: true}
	}

	_, err := s.db.Exec(
		`UPDATE turns SET cache_hit = ?, input_tokens = ?, output_tokens = ?,
		   cached_input_tokens = ?, cache_creation_input_tokens = ?
		 WHERE id = ?`,
		hit, inputTokens, outputTokens, cachedInputTokens, cacheCreationInputTokens, turnID,
	)
	return err
}

// SaveNode inserts or replaces a request-DAG node.
func (s *SQLiteStore) SaveNode(node *types.RequestNode) error {
	created := node.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO requests
		 (request_id, session_id, parent_id, branch_id, turn_number, prompt_hash,
		  prompt_tokens, cache_hit_tokens, output_tokens, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		node.RequestID, node.SessionID, node.ParentID, node.BranchID, node.TurnNumber,
		node.PromptHash, node.PromptTokens, node.CacheHitTokens, node.OutputTokens, created,
	)
	return err
}

// GetNode loads one request-DAG node.
func (s *SQLiteStore) GetNode(requestID string) (*types.RequestNode, error) {
	row := s.db.QueryRow(
		`SELECT request_id, session_id, parent_id, branch_id, turn_number, prompt_hash,
		        prompt_tokens, cache_hit_tokens, output_tokens, created_at
		 FROM requests WHERE request_id = ?`, requestID,
	)
	node := &types.RequestNode{}
	err := row.Scan(
		&node.RequestID, &node.SessionID, &node.ParentID, &node.BranchID, &node.TurnNumber,
		&node.PromptHash, &node.PromptTokens, &node.CacheHitTokens, &node.OutputTokens, &node.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return node, nil
}

// UpdateNodeUsage records the usage that arrived after the response.
func (s *SQLiteStore) UpdateNodeUsage(requestID string, promptTokens, cacheHitTokens, outputTokens int) error {
	_, err := s.db.Exec(
		`UPDATE requests SET prompt_tokens = ?, cache_hit_tokens = ?, output_tokens = ?
		 WHERE request_id = ?`,
		promptTokens, cacheHitTokens, outputTokens, requestID,
	)
	return err
}

// ListSessionNodes returns all request nodes for a session in turn order.
func (s *SQLiteStore) ListSessionNodes(sessionID string) ([]*types.RequestNode, error) {
	rows, err := s.db.Query(
		`SELECT request_id, session_id, parent_id, branch_id, turn_number, prompt_hash,
		        prompt_tokens, cache_hit_tokens, output_tokens, created_at
		 FROM requests WHERE session_id = ? ORDER BY turn_number ASC`, sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var nodes []*types.RequestNode
	for rows.Next() {
		node := &types.RequestNode{}
		if err := rows.Scan(
			&node.RequestID, &node.SessionID, &node.ParentID, &node.BranchID, &node.TurnNumber,
			&node.PromptHash, &node.PromptTokens, &node.CacheHitTokens, &node.OutputTokens, &node.CreatedAt,
		); err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return nodes, rows.Err()
}

// SaveUnit inserts or replaces a cache prefix unit.
func (s *SQLiteStore) SaveUnit(unit *cacheunit.Unit) error {
	created := unit.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	expires := unit.ExpiresAt
	if expires.IsZero() {
		expires = created.Add(6 * time.Hour)
	}
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO cache_units
		 (unit_id, session_id, provider, model, kind, token_len, bytes,
		  created_at, expires_at, confidence)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		unit.UnitID, unit.SessionID, unit.Provider, unit.Model, string(unit.Kind),
		unit.TokenLen, unit.Bytes, created, expires, string(unit.Confidence),
	)
	return err
}

// ListUnits returns active units for a provider/model pair.
func (s *SQLiteStore) ListUnits(provider, model string, now time.Time) ([]*cacheunit.Unit, error) {
	rows, err := s.db.Query(
		`SELECT unit_id, session_id, provider, model, kind, token_len, bytes,
		        created_at, expires_at, confidence
		 FROM cache_units
		 WHERE provider = ? AND model = ? AND expires_at > ?
		 ORDER BY token_len DESC`,
		provider, model, now,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var units []*cacheunit.Unit
	for rows.Next() {
		unit := &cacheunit.Unit{}
		var kind, confidence string
		if err := rows.Scan(
			&unit.UnitID, &unit.SessionID, &unit.Provider, &unit.Model, &kind,
			&unit.TokenLen, &unit.Bytes, &unit.CreatedAt, &unit.ExpiresAt, &confidence,
		); err != nil {
			return nil, err
		}
		unit.Kind = cacheunit.Kind(kind)
		unit.Confidence = cacheunit.Confidence(confidence)
		units = append(units, unit)
	}
	return units, rows.Err()
}
