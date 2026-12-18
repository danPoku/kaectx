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

// HasAntigravity reports whether Antigravity CLI has been used on this
// machine.
func HasAntigravity(home string) bool {
	_, err := os.Stat(AntigravityDir(home))
	return err == nil
}

// antigravityConfig is the part of mcp_config.json this package reads.
// Only the server names matter: an existing kae entry is left alone
// whatever it runs, so its fields are never decoded.
type antigravityConfig struct {
	MCPServers map[string]json.RawMessage `json:"mcpServers"`
}

// antigravityRegistered reports whether mcp_config.json has a kae entry.
// A missing or empty file has none; a file that is not valid JSON is an
// error, so setup never asks agy to add to a file it cannot read.
func antigravityRegistered(home string) (bool, error) {
	path := AntigravityConfigPath(home)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return false, nil
	}
	var cfg antigravityConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return false, fmt.Errorf("parse %s: %w", path, err)
	}
	_, ok := cfg.MCPServers[ServerName]
	return ok, nil
}

// EnsureAntigravity registers kae's MCP server with Antigravity CLI,
// starting command, unless a kae entry is already there. An existing entry
// is left exactly as it is, disabled or not: the user may have set it up
// that way on purpose. When the agy command is not on PATH the change is
// returned as one for the user to make, with the command to run.
func EnsureAntigravity(home string, run Runner, command string, dryRun bool) ([]Change, error) {
	const agent = "antigravity"
	registered, err := antigravityRegistered(home)
	if err != nil {
		return nil, err
	}
	if registered {
		return nil, nil
	}
	// `--` keeps a command that begins with '-' from being read as a flag;
	// agy accepts it after the name, as its own help shows.
	add := []string{"mcp", "add", ServerName, "--", command, "mcp"}
	if _, err := run.LookPath("agy"); err != nil {
		return []Change{{Agent: agent, Manual: true,
			Detail: "the agy command is not on PATH; run: agy " + shellQuote(add)}}, nil
	}
	if !dryRun {
		if out, err := run.Run("agy", add...); err != nil {
			return nil, fmt.Errorf("agy mcp add: %w: %s", err, strings.TrimSpace(out))
		}
	}
	return []Change{{Agent: agent,
		Detail: fmt.Sprintf("registered MCP server %q (%s mcp)", ServerName, command)}}, nil
}
