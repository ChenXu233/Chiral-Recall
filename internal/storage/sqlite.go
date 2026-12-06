package storage

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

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
	// 内存库（":memory:" 或 mode=memory）在每个连接上都是独立数据库，
	// 连接池并发时读写会落到不同的库，表现为“数据写进去了但读不到”。
	// 限制为单连接即可保证同一份内存库；顺带避免 SQLite 写锁竞争。
	if strings.HasPrefix(path, ":memory:") || strings.Contains(path, "mode=memory") {
		db.SetMaxOpenConns(1)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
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

// migrate creates the schema tables if they do not exist.
func (s *SQLiteStore) migrate() error {
	sessions := `CREATE TABLE IF NOT EXISTS sessions (
		id TEXT PRIMARY KEY,
		provider TEXT NOT NULL,
		model TEXT NOT NULL,
		turn_count INTEGER DEFAULT 0,
		cache_hits INTEGER DEFAULT 0,
		cache_misses INTEGER DEFAULT 0,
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
		diff_type TEXT,
		input_tokens INTEGER,
		output_tokens INTEGER,
		cached_input_tokens INTEGER
	);`
	for _, stmt := range []string{sessions, turns} {
		if _, err := s.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// CreateSession inserts a new session row.
func (s *SQLiteStore) CreateSession(session *types.Session) error {
	now := time.Now()
	_, err := s.db.Exec(
		`INSERT INTO sessions (id, provider, model, turn_count, cache_hits, cache_misses, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		session.ID, session.Provider, session.Model,
		session.TurnCount, session.CacheHits, session.CacheMisses,
		now, now,
	)
	return err
}

// GetSession retrieves a session by ID.
func (s *SQLiteStore) GetSession(id string) (*types.Session, error) {
	row := s.db.QueryRow(
		`SELECT id, provider, model, turn_count, cache_hits, cache_misses, created_at, updated_at
		 FROM sessions WHERE id = ?`, id,
	)
	session := &types.Session{}
	err := row.Scan(
		&session.ID, &session.Provider, &session.Model,
		&session.TurnCount, &session.CacheHits, &session.CacheMisses,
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
		`SELECT id, provider, model, turn_count, cache_hits, cache_misses, created_at, updated_at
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
			&session.TurnCount, &session.CacheHits, &session.CacheMisses,
			&session.CreatedAt, &session.UpdatedAt,
		); err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

// AppendTurn inserts a new turn and increments the parent session's turn_count.
func (s *SQLiteStore) AppendTurn(turn *types.Turn) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := time.Now()
	var inputTokens, outputTokens, cachedInputTokens sql.NullInt64
	if turn.TokenUsage != nil {
		inputTokens = sql.NullInt64{Int64: int64(turn.TokenUsage.InputTokens), Valid: true}
		outputTokens = sql.NullInt64{Int64: int64(turn.TokenUsage.OutputTokens), Valid: true}
		cachedInputTokens = sql.NullInt64{Int64: int64(turn.TokenUsage.CachedInputTokens), Valid: true}
	}

	_, err = tx.Exec(
		`INSERT INTO turns (id, session_id, turn_number, timestamp, cache_hit, simulated_hit, diff_type,
		                   input_tokens, output_tokens, cached_input_tokens)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		turn.ID, turn.SessionID, turn.TurnNumber, now, turn.CacheHit, turn.SimulatedHit,
		turn.DiffType, inputTokens, outputTokens, cachedInputTokens,
	)
	if err != nil {
		return err
	}

	_, err = tx.Exec(
		`UPDATE sessions SET turn_count = turn_count + 1, updated_at = ? WHERE id = ?`,
		now, turn.SessionID,
	)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// GetSessionTurns retrieves all turns for a session, ordered by turn_number.
func (s *SQLiteStore) GetSessionTurns(sessionID string) ([]*types.Turn, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, turn_number, timestamp, cache_hit, simulated_hit, diff_type,
		        input_tokens, output_tokens, cached_input_tokens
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
		var inputTokens, outputTokens, cachedInputTokens sql.NullInt64
		if err := rows.Scan(
			&t.ID, &t.SessionID, &t.TurnNumber, &t.Timestamp,
			&cacheHit, &t.SimulatedHit, &t.DiffType,
			&inputTokens, &outputTokens, &cachedInputTokens,
		); err != nil {
			return nil, err
		}
		if cacheHit.Valid {
			t.CacheHit = &cacheHit.Bool
		}
		if inputTokens.Valid || outputTokens.Valid || cachedInputTokens.Valid {
			t.TokenUsage = &types.Usage{
				InputTokens:       int(inputTokens.Int64),
				OutputTokens:      int(outputTokens.Int64),
				CachedInputTokens: int(cachedInputTokens.Int64),
			}
		}
		turns = append(turns, t)
	}
	return turns, rows.Err()
}

// UpdateTurnCacheHit updates the cache_hit flag and token usage for a turn.
func (s *SQLiteStore) UpdateTurnCacheHit(turnID string, hit bool, tokenUsage *types.Usage) error {
	inputTokens := sql.NullInt64{}
	outputTokens := sql.NullInt64{}
	cachedInputTokens := sql.NullInt64{}
	if tokenUsage != nil {
		inputTokens = sql.NullInt64{Int64: int64(tokenUsage.InputTokens), Valid: true}
		outputTokens = sql.NullInt64{Int64: int64(tokenUsage.OutputTokens), Valid: true}
		cachedInputTokens = sql.NullInt64{Int64: int64(tokenUsage.CachedInputTokens), Valid: true}
	}

	_, err := s.db.Exec(
		`UPDATE turns SET cache_hit = ?, input_tokens = ?, output_tokens = ?, cached_input_tokens = ?
		 WHERE id = ?`,
		hit, inputTokens, outputTokens, cachedInputTokens, turnID,
	)
	return err
}
