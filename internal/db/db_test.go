package db

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestMigrationV2ClearsIngestCursors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2.db")

	// First open creates a current (v2) database.
	d, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	d.Close()

	// Simulate a schema-v1 database: old version stamp plus a stored cursor.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`PRAGMA user_version = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO ingest_cursors(source, kind, path)
		VALUES ('claude-code:/tmp/sess.jsonl', 'jsonl', '/tmp/sess.jsonl')`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	// Re-opening must drop the cursors (forcing a full re-parse) and stamp v2.
	d2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer d2.Close()
	var n int
	if err := d2.QueryRow(`SELECT COUNT(*) FROM ingest_cursors`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("cursors after migration = %d, want 0", n)
	}
	var v int
	if err := d2.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != SchemaVersion {
		t.Errorf("user_version = %d, want %d", v, SchemaVersion)
	}
}

func TestFreshDatabaseKeepsNoCursorsAndStampsVersion(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer d.Close()
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM ingest_cursors`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("fresh cursors = %d, want 0", n)
	}
	var v int
	if err := d.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != SchemaVersion {
		t.Errorf("user_version = %d, want %d", v, SchemaVersion)
	}
}
