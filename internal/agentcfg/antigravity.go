// Copyright 2026 Dan Gyinaye Poku
// SPDX-License-Identifier: Apache-2.0

package agentcfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// This file connects Antigravity CLI (`agy`) to kae's MCP server.
//
// Antigravity is handled like Claude Code, not like Codex: it has its own
// `agy mcp add` command, so kae reads the registration file only to see
// whether kae is already there, and makes the change through the agent's
// own tool. The file's shape belongs to Antigravity; asking its command to
// write it is like asking the registry office to amend a record rather than
// writing in its book ourselves.
//
// Read from a real file written by Antigravity CLI 1.5.16 on Windows, after
// `agy mcp add` of one stdio and one http server:
//
//	{"mcpServers": {
//	  "name": {"command": "kae", "args": ["mcp"], "disabled": false, "env": {...}},
//	  "web":  {"serverUrl": "https://...", "headers": {...}, "disabled": false}}}
//
// Before any server is added the file exists and is empty (0 bytes); after
// the last one is removed it holds `{"mcpServers": {}}`. Linux and macOS are
// assumed to use the same path under the home folder (see #93).

// AntigravityDir is the folder Antigravity CLI keeps its data in. Its
// presence is how setup knows the CLI has been used on this machine; it is
// the same folder the Antigravity adapter reads sessions from.
func AntigravityDir(home string) string {
	return filepath.Join(home, ".gemini", "antigravity-cli")
}

// AntigravityConfigPath is where `agy mcp add` records MCP servers.
func AntigravityConfigPath(home string) string {
	return filepath.Join(home, ".gemini", "config", "mcp_config.json")
}

// AntigravityAppDir is the folder the Antigravity desktop app keeps its
// data in, beside the CLI's.
func AntigravityAppDir(home string) string {
	return filepath.Join(home, ".gemini", "antigravity")
}

// HasAntigravity reports whether Antigravity, the CLI or the desktop app,
// has been used on this machine. Either counts: the desktop app reads the
// same mcp_config.json that `agy mcp add` writes, so one registration
// connects both, and kae reads both folders' conversations.
func HasAntigravity(home string) bool {
	for _, dir := range []string{AntigravityDir(home), AntigravityAppDir(home)} {
		if _, err := os.Stat(dir); err == nil {
			return true
		}
	}
	return false
}

// antigravityConfig is the part of mcp_config.json this package reads.
// Entries stay raw, so another server's entry in a shape kae does not expect
// cannot make the file unreadable; only kae's own entry is decoded, and of
// that only `disabled` matters: what it runs is left alone.
type antigravityConfig struct {
	MCPServers map[string]json.RawMessage `json:"mcpServers"`
}

// antigravityEntry is what mcp_config.json says about kae.
type antigravityEntry int

const (
	agyAbsent antigravityEntry = iota
	agyEnabled
	agyDisabled
)

// readAntigravityEntry reports kae's entry in mcp_config.json. A missing or
// empty file has none. A file that is not valid JSON is an error, so setup
// never asks agy to add to a file it cannot read.
func readAntigravityEntry(home string) (antigravityEntry, error) {
	path := AntigravityConfigPath(home)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return agyAbsent, nil
	}
	if err != nil {
		return agyAbsent, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return agyAbsent, nil
	}
	var cfg antigravityConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return agyAbsent, fmt.Errorf("parse %s: %w", path, err)
	}
	raw, ok := cfg.MCPServers[ServerName]
	if !ok {
		return agyAbsent, nil
	}
	var entry struct {
		Disabled bool `json:"disabled"`
	}
	// An entry kae cannot decode is still an entry: it counts as there and
	// enabled, and is left alone like any other.
	if json.Unmarshal(raw, &entry) == nil && entry.Disabled {
		return agyDisabled, nil
	}
	return agyEnabled, nil
}

// EnsureAntigravity registers kae's MCP server with Antigravity CLI,
// starting command, unless a kae entry is already there. An existing entry
// is left exactly as it is: the user may have pointed it somewhere, or
// switched it off, on purpose. A disabled one is reported, with the command
// that switches it back on.
//
// It never returns an error. Antigravity is the last agent setup connects,
// so by the time it runs Claude Code and Codex may already have been
// changed; an unreadable config file or a failing agy must not stop setup
// there, before it reports that work and ingests. Every problem comes back
// as a change for the user to make by hand, like a fitter who finds one
// socket faulty, notes it on the job sheet and finishes the rest of the
// house.
func EnsureAntigravity(home string, run Runner, command string, dryRun bool) []Change {
	const agent = "antigravity"
	// `--` keeps a command that begins with '-' from being read as a flag;
	// agy accepts it after the name, as its own help shows.
	add := []string{"mcp", "add", ServerName, "--", command, "mcp"}
	manual := func(why string) []Change {
		return []Change{{Agent: agent, Manual: true, Detail: why + "; run: agy " + shellQuote(add)}}
	}

	entry, err := readAntigravityEntry(home)
	switch {
	case err != nil:
		// agy would have to add to the same file, so it is fixed first.
		return manual(fmt.Sprintf("could not read %s (%v); fix or remove that file", AntigravityConfigPath(home), err))
	case entry == agyEnabled:
		return nil
	case entry == agyDisabled:
		// `agy mcp enable <name>`, checked against agy 1.5.16's help.
		return []Change{{Agent: agent, Manual: true,
			Detail: "kae is registered but disabled; to use it, run: agy mcp enable " + ServerName}}
	}
	if _, err := run.LookPath("agy"); err != nil {
		return manual("the agy command is not on PATH")
	}
	if !dryRun {
		if out, err := run.Run("agy", add...); err != nil {
			return manual(fmt.Sprintf("agy mcp add failed (%v: %s)", err, strings.TrimSpace(out)))
		}
	}
	return []Change{{Agent: agent,
		Detail: fmt.Sprintf("registered MCP server %q (%s mcp)", ServerName, command)}}
}
