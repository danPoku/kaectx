// Copyright 2026 Dan Gyinaye Poku
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"path/filepath"
	"testing"
)

// Both Antigravity folders, the CLI's and the desktop app's, are roots of
// the same agent. ingestRoots feeds `kae ingest`, the MCP server's catch-up
// and the freshness check; the daemon builds its watch list from the same
// agentSources, so a folder listed here is also watched.
func TestAntigravityRootsIncludeTheDesktopApp(t *testing.T) {
	home := filepath.Join("home", "dev")
	want := map[string]bool{
		filepath.Join(home, ".gemini", "antigravity-cli", "brain"): false,
		filepath.Join(home, ".gemini", "antigravity", "brain"):     false,
	}
	for _, r := range ingestRoots(home) {
		if _, ok := want[r.Dir]; ok {
			if r.Agent != "antigravity" {
				t.Errorf("%s is read as agent %q, want antigravity", r.Dir, r.Agent)
			}
			if got := r.NewAdapter().Agent(); got != "antigravity" {
				t.Errorf("%s is read by the %q adapter", r.Dir, got)
			}
			want[r.Dir] = true
		}
	}
	for dir, found := range want {
		if !found {
			t.Errorf("no ingest root for %s", dir)
		}
	}
	// --path --agent antigravity still finds an adapter.
	if _, err := findAgentSource("antigravity"); err != nil {
		t.Error(err)
	}
}
