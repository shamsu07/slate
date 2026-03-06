package state

import (
	"database/sql"
	"fmt"
)

const currentSchemaVersion = 1

type schemaMigration struct {
	version int
	sql     string
}

var schemaMigrations = []schemaMigration{
	{
		version: 1,
		sql: `
PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
PRAGMA synchronous=NORMAL;

CREATE TABLE IF NOT EXISTS sessions (
    id         TEXT PRIMARY KEY,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    closed_at  TEXT
);

CREATE TABLE IF NOT EXISTS commits (
    id         TEXT PRIMARY KEY,
    parent_id  TEXT,
    session_id TEXT NOT NULL,
    path       TEXT NOT NULL,
    op         TEXT NOT NULL CHECK(op IN ('write', 'delete')),
    timestamp  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    FOREIGN KEY (session_id) REFERENCES sessions(id),
    FOREIGN KEY (parent_id)  REFERENCES commits(id)
);

CREATE INDEX IF NOT EXISTS idx_commits_session_ts ON commits(session_id, timestamp DESC);
CREATE INDEX IF NOT EXISTS idx_commits_path ON commits(path, timestamp DESC);

CREATE TABLE IF NOT EXISTS file_entries (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    commit_id  TEXT NOT NULL,
    session_id TEXT NOT NULL,
    path       TEXT NOT NULL,
    content    BLOB,
    size       INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    FOREIGN KEY (commit_id)  REFERENCES commits(id),
    FOREIGN KEY (session_id) REFERENCES sessions(id)
);

CREATE INDEX IF NOT EXISTS idx_file_entries_lookup ON file_entries(path, session_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_file_entries_prefix ON file_entries(session_id, path);

CREATE TABLE IF NOT EXISTS action_logs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id  TEXT NOT NULL,
    action_type TEXT NOT NULL,
    target      TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL,
    input_json  TEXT NOT NULL DEFAULT '',
    output_json TEXT NOT NULL DEFAULT '',
    error_text  TEXT NOT NULL DEFAULT '',
    started_at  TEXT NOT NULL,
    finished_at TEXT NOT NULL,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    FOREIGN KEY (session_id) REFERENCES sessions(id)
);

CREATE INDEX IF NOT EXISTS idx_action_logs_finished_at ON action_logs(finished_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_action_logs_session_finished_at ON action_logs(session_id, finished_at DESC, id DESC);

INSERT OR IGNORE INTO sessions (id) VALUES ('base');
`,
	},
}

func SchemaVersion() int {
	return currentSchemaVersion
}

func applyMigrations(db *sql.DB) error {
	version, err := schemaVersion(db)
	if err != nil {
		return err
	}

	if version == 0 {
		legacy, err := hasLegacySchema(db)
		if err != nil {
			return err
		}
		if legacy {
			if _, err := db.Exec(schemaMigrations[0].sql); err != nil {
				return fmt.Errorf("reconcile legacy schema: %w", err)
			}
			if err := setSchemaVersion(db, currentSchemaVersion); err != nil {
				return err
			}
			return nil
		}
	}

	for _, migration := range schemaMigrations {
		if migration.version <= version {
			continue
		}
		if _, err := db.Exec(migration.sql); err != nil {
			return fmt.Errorf("apply schema migration %d: %w", migration.version, err)
		}
		if err := setSchemaVersion(db, migration.version); err != nil {
			return err
		}
		version = migration.version
	}
	return nil
}

func schemaVersion(db *sql.DB) (int, error) {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}

func setSchemaVersion(db *sql.DB, version int) error {
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, version)); err != nil {
		return fmt.Errorf("set schema version %d: %w", version, err)
	}
	return nil
}

func hasLegacySchema(db *sql.DB) (bool, error) {
	var count int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'table' AND name IN ('sessions', 'commits', 'file_entries', 'action_logs')
	`).Scan(&count); err != nil {
		return false, fmt.Errorf("inspect legacy schema: %w", err)
	}
	return count > 0, nil
}
