package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

type Store struct {
	db      *sql.DB
	nowFunc func() time.Time
}

func (s *Store) SetNowFunc(fn func() time.Time) {
	s.nowFunc = fn
}

func (s *Store) now() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc()
	}
	return time.Now()
}

func Open(dbPath string) (*Store, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("db path is required")
	}

	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
	}

	dsn := buildDSN(dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// Single-writer SQLite connection avoids SQLITE_BUSY within a single process,
	// while per-connection DSN pragmas guarantee foreign_keys and busy_timeout on every connection.
	db.SetMaxOpenConns(1)

	s := &Store{db: db}
	if err := s.initSchema(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}

	return s, nil
}

func buildDSN(dbPath string) string {
	params := url.Values{}
	params.Add("_pragma", "foreign_keys(1)")
	params.Add("_pragma", "busy_timeout(5000)")
	if dbPath != ":memory:" {
		params.Add("_pragma", "journal_mode(WAL)")
	}
	u := url.URL{
		Scheme:   "file",
		Opaque:   dbPath,
		RawQuery: params.Encode(),
	}
	return u.String()
}

func (s *Store) initSchema(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	if version == currentSchemaVersion {
		return s.ensureHouseholdMemberIDColumn(ctx)
	}
	if version > currentSchemaVersion {
		return fmt.Errorf("database schema version %d is newer than supported version %d", version, currentSchemaVersion)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin schema init tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if version < 1 {
		if _, err := tx.ExecContext(ctx, schemaV1SQL); err != nil {
			return fmt.Errorf("apply v1 schema: %w", err)
		}

		now := time.Now().UTC().Format(time.RFC3339)
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO instance_config (id, cookbook_title, timezone, updated_at)
			VALUES (1, 'Recipe Lab', 'Pacific/Auckland', ?)
		`, now); err != nil {
			return fmt.Errorf("seed instance_config: %w", err)
		}
	}

	if version < 2 {
		if _, err := tx.ExecContext(ctx, schemaV2SQL); err != nil {
			return fmt.Errorf("apply v2 schema: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", currentSchemaVersion)); err != nil {
		return fmt.Errorf("set schema version: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema init tx: %w", err)
	}
	return s.ensureHouseholdMemberIDColumn(ctx)
}

func (s *Store) ensureHouseholdMemberIDColumn(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(household_members)`)
	if err != nil {
		return fmt.Errorf("inspect household_members columns: %w", err)
	}
	hasID := false
	for rows.Next() {
		var cid int
		var name, ctype string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan household_members column info: %w", err)
		}
		if name == "id" {
			hasID = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate household_members column info: %w", err)
	}
	_ = rows.Close()

	if !hasID {
		if _, err := s.db.ExecContext(ctx, `ALTER TABLE household_members ADD COLUMN id TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("add id column to household_members: %w", err)
		}
	}
	return s.backfillHouseholdMemberIDs(ctx)
}

func (s *Store) backfillHouseholdMemberIDs(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT email FROM household_members WHERE id = '' OR id IS NULL`)
	if err != nil {
		return fmt.Errorf("query household_members missing id: %w", err)
	}
	var emails []string
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan household_member email for id backfill: %w", err)
		}
		emails = append(emails, email)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate household_members for id backfill: %w", err)
	}
	_ = rows.Close()

	for _, email := range emails {
		if _, err := s.db.ExecContext(ctx, `UPDATE household_members SET id = ? WHERE email = ? AND (id = '' OR id IS NULL)`, uuid.NewString(), email); err != nil {
			return fmt.Errorf("backfill random uuid for household_member %q: %w", email, err)
		}
	}
	return nil
}

func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *Store) Close() error {
	return s.db.Close()
}
