// Copyright 2026 Dan Gyinaye Poku
// SPDX-License-Identifier: Apache-2.0

package handoff_test

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danPoku/kaectx/internal/handoff"
	"github.com/danPoku/kaectx/internal/ingest"
	"github.com/danPoku/kaectx/internal/ingest/claudecode"
	"github.com/danPoku/kaectx/internal/store"
)

// A handoff Build assembles from a real session is stored exactly as built:
// Save's redaction pass must not eat the session id, paths or the
// get_session line that make the handoff usable.
func TestSaveKeepsABuiltHandoffIntact(t *testing.T) {
	db, projectID := ingestedFixture(t)
	note, err := handoff.Build(db, projectID, "claude-code:sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note.Body, "get_session(session_id=") {
		t.Fatalf("fixture handoff has no get_session line to protect:\n%s", note.Body)
	}
	id, _, err := handoff.Save(db, projectID, note)
	if err != nil {
		t.Fatal(err)
	}
	var title, body string
	if err := db.QueryRow(`SELECT title, body FROM notes WHERE id = ?`, id).Scan(&title, &body); err != nil {
		t.Fatal(err)
	}
	if title != note.Title || body != note.Body {
		t.Errorf("Save changed a built handoff.\nbuilt:\n%s\n%s\nstored:\n%s\n%s", note.Title, note.Body, title, body)
	}
}

// ingestedFixture opens a migrated database holding the Claude Code fixture
// session, and returns it with the session's project id.
func ingestedFixture(t *testing.T) (*sql.DB, int64) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "kae.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := ingest.Run(db, claudecode.New(), filepath.Join("..", "ingest", "claudecode", "testdata", "session.jsonl")); err != nil {
		t.Fatal(err)
	}
	projectID, found, err := store.LookupProject(db, "/home/dev/proj")
	if err != nil || !found {
		t.Fatalf("fixture project not found: %v", err)
	}
	return db, projectID
}

// Save redacts what it is given, even though Build only ever quotes stored
// (already redacted) data: Save is exported, and a caller that assembles a
// Note some other way must not be able to store a secret through it (#115).
func TestSaveRedacts(t *testing.T) {
	// A real ingested session, so the note's project and session exist.
	db, projectID := ingestedFixture(t)

	const ghToken = "ghp_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	id, _, err := handoff.Save(db, projectID, handoff.Note{
		SessionID: "claude-code:sess-1",
		Title:     "Handoff: push with " + ghToken,
		Body:      "Last step:\nGITHUB_TOKEN=" + ghToken,
	})
	if err != nil {
		t.Fatal(err)
	}

	var title, body string
	if err := db.QueryRow(`SELECT title, body FROM notes WHERE id = ?`, id).Scan(&title, &body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(title+body, ghToken) {
		t.Fatalf("token stored unredacted:\n%s\n%s", title, body)
	}
	if title != "Handoff: push with [REDACTED]" || body != "Last step:\nGITHUB_TOKEN=[REDACTED]" {
		t.Errorf("stored note = %q / %q, want only the token replaced", title, body)
	}
}
