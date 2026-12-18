// Copyright 2026 Dan Gyinaye Poku
// SPDX-License-Identifier: Apache-2.0

package handoff_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/danPoku/kaectx/internal/handoff"
	"github.com/danPoku/kaectx/internal/ingest"
	"github.com/danPoku/kaectx/internal/ingest/claudecode"
	"github.com/danPoku/kaectx/internal/store"
)

// Save redacts what it is given, even though Build only ever quotes stored
// (already redacted) data: Save is exported, and a caller that assembles a
// Note some other way must not be able to store a secret through it (#115).
func TestSaveRedacts(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "kae.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	// A real ingested session, so the note's project and session exist.
	if err := ingest.Run(db, claudecode.New(), filepath.Join("..", "ingest", "claudecode", "testdata", "session.jsonl")); err != nil {
		t.Fatal(err)
	}
	projectID, found, err := store.LookupProject(db, "/home/dev/proj")
	if err != nil || !found {
		t.Fatalf("fixture project not found: %v", err)
	}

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
