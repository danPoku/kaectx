// Copyright 2026 Dan Gyinaye Poku
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/danPoku/kaectx/internal/store"
)

func TestCallsIn(t *testing.T) {
	cases := []struct {
		name     string
		toolName string
		content  string
		want     []string
	}{
		{"claude mcp tool", "mcp__ctx__search_context", `{"query":"promotion"}`, []string{"search_context"}},
		{"renamed server", "mcp__kae__get_chunk", `{"chunk_id":1}`, []string{"get_chunk"}},
		{"another mcp server", "mcp__sentry__search_issues", `{}`, nil},
		// The shape Codex writes: JavaScript run through its one exec tool.
		{"codex script", "exec", `const r=await tools.mcp__ctx__search_context({query:"x"});text(r)`, []string{"search_context"}},
		{"codex script, two tools", "exec", `await Promise.all([tools.mcp__ctx__search_context({q:1}),tools.mcp__ctx__search_notes ({q:2})])`, []string{"search_context", "search_notes"}},
		{"codex cli", "exec", `const r = await tools.exec_command({"cmd":"ctx search 'licence renewal' --limit 10","workdir":"C:\\x"})`, []string{"cli"}},
		{"claude cli after cd", "Bash", `{"command":"cd /repo && kae search promotion"}`, []string{"cli"}},
		// Writing about kae is not using it: this is a README edit.
		{"heredoc mentioning the cli", "Bash", `{"command":"python - <<'EOF'\ns.replace('kae search foo','kae search bar')\nEOF"}`, nil},
		{"edit tool is never a call", "Edit", `tools.mcp__ctx__search_context(`, nil},
		{"plain shell", "Bash", `{"command":"git status"}`, nil},
		// A shell command that writes script text to a file ran nothing.
		{"shell writing script source", "Bash", `{"command":"echo \"tools.mcp__ctx__search_context({query:'x'})\" > probe.js"}`, nil},
		{"windows binary name", "PowerShell", `{"command":"kae.exe search promotion"}`, []string{"cli"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := callsIn(tc.toolName, tc.content); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("callsIn = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNamesKae(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{"search context", true},
		{"Seach context on the global search and the recent work", true},
		{"search recent context Open handoff note #5", true},
		{"search claude code context for drug identification", true},
		{"use kae to find it", true},
		{"ctx checkpoint", true},
		{"check ctx for the earlier decision", true},
		{"call mcp__ctx__recent_sessions", true},
		{"what does recent_sessions say?", true},
		{"Use get_session to read session abc", true},
		{"run explain_file on the adapter", true},
		// Phrasings the first version of the rule missed on real turns.
		{"Context search this session (last night) and continue", true},
		{"ctx", true},
		{`ctx for "drug identification handoff".`, true},
		{"include ctx context as well of this session", true},
		{"perform a review of ctx's performance so far", true},
		{"continue ctx as note #4", true},
		// Questions kae can answer, asked without naming it. These are the
		// cases the measure exists to count as the agent's own choice.
		{"which session worked or is working on this branch", false},
		{"seems another session is working on the promotion. Confirm", false},
		{"Has MFA been turned off in prod?", false},
		// Pasted Go: ctx is a variable here, not the tool.
		{"func run(ctx context.Context) error { return db.PingContext(ctx) }", false},
		{"ctx, cancel := context.WithTimeout(ctx, time.Second)", false},
		{"rows, err := db.QueryContext(ctx, q)\nif ctx.Err() != nil {", false},
		{"give me more context on the search endpoint", false},
	}
	for _, tc := range cases {
		if got := namesKae(tc.text); got != tc.want {
			t.Errorf("namesKae(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestKindOfTurn(t *testing.T) {
	cases := []struct {
		text string
		want turnKind
	}{
		{"continue", turnNudge},
		{"go ahead", turnNudge},
		{"okay, carry on please.", turnNudge},
		// Short, but each states a task of its own.
		{"status update?", turnReal},
		{"rename the helper", turnReal},
		{"merge", turnReal},
		{"ctx checkpoint", turnReal}, // short, but it names kae
		{"ctx", turnReal},
		{"promote dev to staging", turnReal},
		{"[Request interrupted by user]", turnNoise},
		{"<note/>\nThis session is being continued from a previous conversation that ran out of context.", turnSummary},
	}
	for _, tc := range cases {
		if got := kindOfTurn(tc.text); got != tc.want {
			t.Errorf("kindOfTurn(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}

// Shorthand for building a session's messages.
func user(seq int, text string) message {
	return message{seq: seq, role: "user", kind: "text", content: text}
}
func event(seq int, text string) message {
	return message{seq: seq, role: "system", kind: "event", content: text}
}
func call(seq int, tool, content string) message {
	return message{seq: seq, role: "assistant", kind: "tool_call", toolName: tool, content: content, at: "2026-11-30T12:43:07Z"}
}

func TestClassifySession(t *testing.T) {
	search := func(seq int) message { return call(seq, "mcp__ctx__search_context", `{"query":"q"}`) }
	cases := []struct {
		name string
		msgs []message
		want []class
	}{
		{
			// Issue #97's acceptance case: the agent answered from git, and
			// searched only when the user typed "search context".
			"the 30 Nov search is prompted",
			[]message{
				user(0, "seems another session is working on the promotion. Confirm"),
				call(1, "Bash", `{"command":"git fetch"}`),
				user(2, "search context"),
				search(3),
				call(4, "mcp__ctx__get_chunk", `{"chunk_id":20537}`),
			},
			[]class{classPrompted},
		},
		{
			"a question that does not name kae is unprompted",
			[]message{user(0, "which session worked on this branch?"), search(1)},
			[]class{classUnprompted},
		},
		{
			"a nudge inherits the request before it",
			[]message{user(0, "search context for the payment rails plan"), search(1), user(2, "continue"), search(3)},
			[]class{classPrompted, classPrompted},
		},
		{
			"a short new task does not inherit an earlier request",
			[]message{user(0, "search context for payment rails"), search(1), user(2, "rename the helper"), search(3)},
			[]class{classPrompted, classUnprompted},
		},
		{
			"a nudge after an ordinary request stays unprompted",
			[]message{user(0, "fix the failing tender test"), user(1, "go ahead"), search(2)},
			[]class{classUnprompted},
		},
		{
			"a skill body that names kae makes it instructed",
			[]message{user(0, "/niora-defect-delivery 1092"), event(1, "Base directory for this skill: x\nFirst search context for earlier attempts."), search(2)},
			[]class{classInstructed},
		},
		{
			"text injected after the call cannot have caused it",
			[]message{user(0, "why did the deploy fail?"), search(1), event(2, "Another session says: use kae")},
			[]class{classUnprompted},
		},
		{
			"a compaction summary hides the request",
			[]message{user(0, "This session is being continued from a previous conversation that ran out of context. Summary: ..."), search(1)},
			[]class{classUnknown},
		},
		{
			"a nudge after a summary is unknown too",
			[]message{user(0, "This session is being continued from a previous conversation."), user(1, "continue"), search(2)},
			[]class{classUnknown},
		},
		{
			"an interruption does not open a new exchange",
			[]message{user(0, "search context for the MFA decision"), user(1, "[Request interrupted by user]"), search(2)},
			[]class{classPrompted},
		},
		{
			"follow-ups and status checks alone are not counted",
			[]message{user(0, "carry on with the review of the PR"), call(1, "mcp__ctx__checkpoint_status", `{}`), call(2, "mcp__ctx__record_retrieval_outcome", `{}`)},
			nil,
		},
		{
			"several searches in one exchange count once",
			[]message{user(0, "what happened to PR 1123?"), search(1), search(2), call(3, "mcp__ctx__get_session", `{}`)},
			[]class{classUnprompted},
		},
		{
			"a call before any user turn is unknown",
			[]message{search(0)},
			[]class{classUnknown},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []class
			for _, ex := range classifySession("s", "claude-code", tc.msgs) {
				got = append(got, ex.Class)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("classes = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestStandingInstructionsAndTools(t *testing.T) {
	// Codex records AGENTS.md before the first user turn.
	exs := classifySession("codex:1", "codex", []message{
		event(0, "# AGENTS.md instructions\nSearch context before starting work."),
		user(1, "how do clinics pay suppliers?"),
		call(2, "exec", `const r=await tools.mcp__ctx__search_context({query:"x"})`),
		call(3, "exec", `await tools.mcp__ctx__get_chunk({chunk_id:1})`),
	})
	if len(exs) != 1 {
		t.Fatalf("got %d exchanges, want 1", len(exs))
	}
	ex := exs[0]
	if ex.AsksAboutSessions {
		t.Error("a question about suppliers was taken for a question about sessions")
	}
	if ex.Class != classUnprompted || !ex.Standing {
		t.Errorf("class = %s, standing = %v; want unprompted with standing instructions", ex.Class, ex.Standing)
	}
	if want := []string{"search_context", "get_chunk"}; !reflect.DeepEqual(ex.Tools, want) {
		t.Errorf("tools = %v, want %v", ex.Tools, want)
	}
	if ex.TurnSeq != 1 || ex.CallSeq != 2 {
		t.Errorf("turn_seq = %d, call_seq = %d; want 1 and 2", ex.TurnSeq, ex.CallSeq)
	}
}

func TestUnpromptedSplitAndWhy(t *testing.T) {
	search := call(1, "mcp__ctx__search_context", `{"query":"q"}`)
	cases := []struct {
		turn        string
		wantClass   class
		wantHistory bool
		wantWhy     string
	}{
		{"which session worked on this branch?", classUnprompted, true, ""},
		{"continue where we left off", classUnprompted, true, ""},
		{"which sesssion worked or is working on this branch", classUnprompted, true, ""}, // a real typo
		{"Has MFA been turned off in prod?", classUnprompted, false, ""},
		{"please search context for the MFA decision", classPrompted, false, "search context"},
	}
	for _, tc := range cases {
		exs := classifySession("s", "claude-code", []message{user(0, tc.turn), search})
		if len(exs) != 1 {
			t.Fatalf("%q: got %d exchanges, want 1", tc.turn, len(exs))
		}
		ex := exs[0]
		if ex.Class != tc.wantClass || ex.AsksAboutSessions != tc.wantHistory {
			t.Errorf("%q: class = %s, asks about sessions = %v; want %s, %v", tc.turn, ex.Class, ex.AsksAboutSessions, tc.wantClass, tc.wantHistory)
		}
		if (tc.wantWhy == "") != (ex.Why == "") || !strings.Contains(ex.Why, tc.wantWhy) {
			t.Errorf("%q: why = %q, want it to contain %q", tc.turn, ex.Why, tc.wantWhy)
		}
	}
}

func TestWeekOf(t *testing.T) {
	cases := []struct{ ts, want string }{
		{"2026-11-30T12:43:07.394Z", "2026-11-30"}, // a Monday
		{"2026-12-06T23:59:59Z", "2026-11-30"},     // the Sunday that ends that week
		{"2026-12-07T00:00:00Z", "2026-12-07"},
		{"", ""},
		{"not a time", ""},
	}
	for _, tc := range cases {
		if got := weekOf(tc.ts); got != tc.want {
			t.Errorf("weekOf(%q) = %q, want %q", tc.ts, got, tc.want)
		}
	}
}

// fixtureDB builds a small database with a claude-code session holding one
// prompted and one unprompted exchange, a codex session that calls kae from
// inside exec, and a session that never used kae. It returns the path with
// the database closed and its WAL folded in, as a copy handed to the tool
// would be.
func fixtureDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kae.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO projects(id, name, git_remote) VALUES (1, 'example-api', 'github.com/example/example-api')`,
		`INSERT INTO sessions(id, agent, native_id, project_id, started_at) VALUES
			('claude-code:a', 'claude-code', 'a', 1, '2026-11-30T09:00:00Z'),
			('claude-code:b', 'claude-code', 'b', 1, '2026-12-01T09:00:00Z'),
			('codex:c', 'codex', 'c', 1, '2026-11-24T10:00:00Z')`,
		`INSERT INTO messages(session_id, seq, role, kind, tool_name, content, created_at) VALUES
			('claude-code:a', 0, 'user', 'text', NULL, 'which session is promoting?', '2026-11-30T09:00:00Z'),
			('claude-code:a', 1, 'assistant', 'tool_call', 'mcp__ctx__search_context', '{"query":"promotion"}', '2026-11-30T09:00:05Z'),
			('claude-code:a', 2, 'tool', 'tool_result', 'mcp__ctx__search_context', '{"results":[]}', '2026-11-30T09:00:06Z'),
			('claude-code:a', 3, 'user', 'text', NULL, 'search context', '2026-11-30T09:05:00Z'),
			('claude-code:a', 4, 'assistant', 'tool_call', 'mcp__ctx__search_context', '{"query":"promote"}', '2026-11-30T09:05:05Z'),
			('claude-code:a', 5, 'assistant', 'tool_call', 'mcp__ctx__get_chunk', '{"chunk_id":1}', '2026-11-30T09:05:09Z'),
			('claude-code:b', 0, 'user', 'text', NULL, 'rename the helper', '2026-12-01T09:00:00Z'),
			('claude-code:b', 1, 'assistant', 'tool_call', 'Bash', '{"command":"git status"}', '2026-12-01T09:00:05Z'),
			('codex:c', 0, 'user', 'text', NULL, 'search context on the payment rails strategy', '2026-11-24T10:00:00Z'),
			('codex:c', 1, 'assistant', 'tool_call', 'exec', 'const r=await tools.mcp__ctx__search_context({query:"rails"})', '2026-11-24T10:00:05Z')`,
		`PRAGMA wal_checkpoint(TRUNCATE)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt[:40], err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunReportsAndNeverWrites(t *testing.T) {
	path := fixtureDB(t)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	detail := filepath.Join(t.TempDir(), "detail.tsv")
	var out bytes.Buffer
	if err := run(path, detail, &out); err != nil {
		t.Fatalf("run: %v\n%s", err, out.String())
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		t.Error("the database file changed")
	}
	report := out.String()
	for _, want := range []string{
		// Two claude-code sessions, one used kae: one prompted and one
		// unprompted exchange, three kae calls.
		"| claude-code | 2 | 1 | 2 | 1 | 0 | 1 | 0 | 50% | 3 |",
		// Codex's call is found inside exec.
		"| codex | 1 | 1 | 1 | 1 | 0 | 0 | 0 | 0% | 1 |",
		"| 2026-11-30 | 2 | 1 | 1 | 0 | 1 | 0 | 50% |",
		"claude-code: in 1 of the 1 unprompted exchanges the user asked about a session",
		"Database file unchanged by this run (size and modification time): true",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report is missing %q\n%s", want, report)
		}
	}
	// The public report must not carry conversation text.
	if strings.Contains(report, "promoting") || strings.Contains(report, "payment rails") {
		t.Errorf("the report leaked turn text:\n%s", report)
	}
	rows, err := os.ReadFile(detail)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(rows), "\n"); got != 4 { // header + three exchanges
		t.Errorf("detail has %d lines, want 4:\n%s", got, rows)
	}
	// The leading tab matters: without it "unprompted" would satisfy a
	// search for "prompted".
	if !strings.Contains(string(rows), "\tprompted\tclaude-code\tclaude-code:a\t3\t4") {
		t.Errorf("detail is missing the prompted exchange:\n%s", rows)
	}
}

func TestDetailPathMustNotBeTheDatabase(t *testing.T) {
	path := fixtureDB(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(path, path, &out); err == nil {
		t.Error("run accepted the database as its detail file")
	}
	// A second spelling of the same file must be caught too.
	if err := run(path, filepath.Join(filepath.Dir(path), ".", filepath.Base(path)), &out); err == nil {
		t.Error("run accepted another spelling of the database path")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the database was overwritten")
	}
}

func TestDetailReplacesAnExistingFile(t *testing.T) {
	detail := filepath.Join(t.TempDir(), "detail.tsv")
	if err := os.WriteFile(detail, []byte("old contents"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeDetail(detail, []exchange{{SessionID: "s", Agent: "codex", Class: classPrompted}}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(detail)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "old contents") || !strings.Contains(string(got), "\tprompted\tcodex\ts\t") {
		t.Errorf("detail was not replaced:\n%s", got)
	}
	// Windows has no owner/group/other bits to check.
	if runtime.GOOS != "windows" {
		info, err := os.Stat(detail)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("detail mode = %o, want 600", perm)
		}
	}
	// No temporary file is left beside it.
	entries, err := os.ReadDir(filepath.Dir(detail))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("found %d files beside the detail file, want only it", len(entries))
	}
}

func TestSessionCountsUseTheSessionStartWeek(t *testing.T) {
	// The session starts on Sunday 29 Nov and first searches on Monday 30
	// Nov. Both session columns belong to the week of 23 Nov; the exchange
	// belongs to the week of 30 Nov.
	exs := []exchange{{SessionID: "s", Agent: "claude-code", Class: classUnprompted, At: "2026-11-30T00:10:00Z", SessionStart: "2026-11-29T23:50:00Z", Tools: []string{"search_context"}}}
	sessions := map[string]map[string]int{"claude-code": {"2026-11-23": 1}}
	_, weeks, byWeek, total := summarise(exs, sessions)
	if got := total["claude-code"]; got.Sessions != 1 || got.KaeSessions != 1 {
		t.Errorf("total sessions = %d, used kae = %d; want 1 and 1", got.Sessions, got.KaeSessions)
	}
	if got := byWeek["claude-code"]["2026-11-23"]; got == nil || got.Sessions != 1 || got.KaeSessions != 1 || got.Unprompted != 0 {
		t.Errorf("week of 23 Nov = %+v; want one session that used kae and no exchange", got)
	}
	if got := byWeek["claude-code"]["2026-11-30"]; got == nil || got.Unprompted != 1 || got.KaeSessions != 0 {
		t.Errorf("week of 30 Nov = %+v; want the exchange and no session", got)
	}
	if want := []string{"2026-11-23", "2026-11-30"}; !reflect.DeepEqual(weeks["claude-code"], want) {
		t.Errorf("weeks = %v, want %v", weeks["claude-code"], want)
	}
}
