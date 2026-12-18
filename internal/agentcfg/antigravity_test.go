// Copyright 2026 Dan Gyinaye Poku
// SPDX-License-Identifier: Apache-2.0

package agentcfg

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// realAntigravityConfig is mcp_config.json exactly as Antigravity CLI 1.5.16
// wrote it after `agy mcp add` of one stdio server (with an env var) and one
// http server (with a header). The servers were throwaway probes, so it
// holds nothing to redact.
func realAntigravityConfig(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "antigravity-mcp_config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// recordingRunner records the commands it is asked to run and changes
// nothing, so a test can tell that kae itself never wrote the file.
type recordingRunner struct {
	missing bool
	fail    bool // Run exits non-zero, as agy does on a bad argument
	calls   [][]string
}

func (r *recordingRunner) LookPath(name string) (string, error) {
	if r.missing {
		return "", os.ErrNotExist
	}
	return "/usr/bin/" + name, nil
}

func (r *recordingRunner) Run(name string, args ...string) (string, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	if r.fail {
		return "boom", errors.New("exit status 1")
	}
	return "", nil
}

func (r *recordingRunner) Start(name string, args ...string) error {
	r.calls = append(r.calls, append([]string{"start", name}, args...))
	return nil
}

func TestEnsureAntigravity(t *testing.T) {
	addCall := []string{"agy", "mcp", "add", "kae", "--", "/opt/kae", "mcp"}
	cases := []struct {
		name string
		// config is the file's content; nil means no file at all.
		config  []byte
		missing bool // agy is not on PATH
		fail    bool // agy mcp add exits non-zero
		dryRun  bool

		wantCalls  [][]string
		wantDetail string // substring of the one change; "" means no change
		wantManual bool
	}{
		{name: "no file yet", config: nil,
			wantCalls: [][]string{addCall}, wantDetail: `registered MCP server "kae" (/opt/kae mcp)`},
		{name: "empty file, as agy leaves it before the first add", config: []byte{},
			wantCalls: [][]string{addCall}, wantDetail: `registered MCP server "kae"`},
		{name: "other servers registered", config: realAntigravityConfig(t),
			wantCalls: [][]string{addCall}, wantDetail: `registered MCP server "kae"`},
		{name: "all servers removed", config: []byte(`{"mcpServers": {}}`),
			wantCalls: [][]string{addCall}, wantDetail: `registered MCP server "kae"`},
		{name: "kae already there, pointing elsewhere",
			config: []byte(`{"mcpServers": {"kae": {"command": "/elsewhere/kae", "args": ["mcp"], "disabled": false}}}`)},
		{name: "kae there but disabled: left alone, and said",
			config:     []byte(`{"mcpServers": {"kae": {"command": "/elsewhere/kae", "args": ["mcp"], "disabled": true}}}`),
			wantDetail: "registered but disabled; to use it, run: agy mcp enable kae", wantManual: true},
		{name: "dry run", config: []byte{}, dryRun: true,
			wantDetail: `registered MCP server "kae"`},
		{name: "agy not on PATH", config: []byte{}, missing: true,
			wantDetail: "run: agy mcp add kae -- /opt/kae mcp", wantManual: true},
		{name: "another server's entry in an odd shape is tolerated",
			config:    []byte(`{"mcpServers": {"odd": "not an object", "other": {"disabled": "no"}}}`),
			wantCalls: [][]string{addCall}, wantDetail: `registered MCP server "kae"`},
		{name: "malformed JSON: nothing run, the file named first", config: []byte(`{"mcpServers": `),
			wantDetail: "fix or remove that file; run: agy mcp add kae", wantManual: true},
		{name: "agy fails: the command given", config: []byte{}, fail: true,
			wantCalls: [][]string{addCall}, wantDetail: "agy mcp add failed", wantManual: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			path := AntigravityConfigPath(home)
			if c.config != nil {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, c.config, 0600); err != nil {
					t.Fatal(err)
				}
			}
			run := &recordingRunner{missing: c.missing, fail: c.fail}

			got := EnsureAntigravity(home, run, "/opt/kae", c.dryRun)
			if !reflect.DeepEqual(run.calls, c.wantCalls) {
				t.Errorf("calls = %v, want %v", run.calls, c.wantCalls)
			}
			switch {
			case c.wantDetail == "" && len(got) != 0:
				t.Errorf("want no change, got %+v", got)
			case c.wantDetail != "":
				if len(got) != 1 || !strings.Contains(got[0].Detail, c.wantDetail) || got[0].Manual != c.wantManual || got[0].Agent != "antigravity" {
					t.Errorf("change = %+v, want one antigravity change containing %q, manual %v", got, c.wantDetail, c.wantManual)
				}
			}

			// kae only reads the file; any change goes through agy.
			after, _ := os.ReadFile(path)
			if c.config != nil && !bytes.Equal(after, c.config) {
				t.Errorf("kae wrote mcp_config.json itself:\n%s", after)
			}
			if c.config == nil {
				if _, err := os.Stat(path); err == nil {
					t.Error("kae created mcp_config.json itself")
				}
			}
		})
	}
}

func TestHasAntigravity(t *testing.T) {
	if HasAntigravity(t.TempDir()) {
		t.Fatal("empty home reported as having Antigravity")
	}
	// Either folder counts: the CLI's, or the desktop app's alone (it reads
	// the same mcp_config.json, so registering kae connects it too).
	for _, dir := range []func(string) string{AntigravityDir, AntigravityAppDir} {
		home := t.TempDir()
		if err := os.MkdirAll(dir(home), 0700); err != nil {
			t.Fatal(err)
		}
		if !HasAntigravity(home) {
			t.Errorf("%s not detected", dir(home))
		}
	}
	// Another tool's folder under ~/.gemini does not.
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	if HasAntigravity(home) {
		t.Error("~/.gemini alone taken for Antigravity")
	}
}
