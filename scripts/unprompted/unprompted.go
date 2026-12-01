// Copyright 2026 Dan Gyinaye Poku
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"database/sql"
	"regexp"
	"sort"
	"strings"
	"time"
)

// The question this file answers is "who decided to consult kae: the user or
// the agent?". Think of a new clerk and the firm's archive room. A clerk who
// only walks to the archive when the manager says "go and check the archive"
// has not learned what the archive is for; one who goes because the question
// in front of them is an archive question has. Both visits look identical in
// the archive's own visitor book (kae's retrieval tables), so the answer has
// to come from the conversation: what was said just before the visit.
//
// The unit is the exchange: one user turn and everything the agent did until
// the next one. An exchange is counted when the agent made at least one
// retrieval call in it, and it gets one class from what led up to that call.

// class is why an exchange consulted kae.
type class string

const (
	// classPrompted: the user's own turn named kae ("search context", "ctx",
	// a tool name). The manager sent the clerk.
	classPrompted class = "prompted"
	// classInstructed: the user did not name kae, but text injected into the
	// exchange before the call did: a skill body, or a message from another
	// agent. A standing procedure sent the clerk.
	classInstructed class = "instructed"
	// classUnprompted: nothing in the exchange named kae. The clerk went
	// because the question called for it.
	classUnprompted class = "unprompted"
	// classUnknown: the turn before the call is a compaction summary, or
	// there is no user turn at all, so the real request is not in the log.
	classUnknown class = "unknown"
)

// entryTools are the calls that start a retrieval: the agent chose to look
// something up. Follow-ups (get_chunk, record_*_outcome) and the milestone
// checks (checkpoint_status, feedback_status) only happen because of an
// earlier decision or a standing instruction, so they are counted as calls
// but never make an exchange count on their own. "cli" is `kae search` (or
// the old `ctx search`) run through a shell tool.
var entryTools = map[string]bool{
	"search_context":    true,
	"search_notes":      true,
	"recent_sessions":   true,
	"get_session":       true,
	"sessions_touching": true,
	"explain_file":      true,
	"get_brief":         true,
	"get_handoff":       true,
	"cli":               true,
}

// An agent can reach kae without a tool call of kae's own, in two ways.
//
// scriptTools run JavaScript whose `tools.x(...)` expressions are real tool
// calls. Codex is the reason this exists: it has one `exec` tool, so its kae
// calls are recorded as `tools.mcp__ctx__search_context({...})` inside an
// exec call. Matching on tool_name alone reports zero kae use for Codex,
// which is false.
//
// shellTools run a command line, where the only way to reach kae is its CLI.
// The same `tools.mcp__ctx__...` text in a shell command is a file being
// written, not a call being made, so it is not looked for there.
var (
	scriptTools = map[string]bool{"exec": true}
	shellTools  = map[string]bool{"Bash": true, "PowerShell": true, "exec": true, "shell": true, "run_command": true}
)

var (
	// mcpInScript finds kae MCP calls made from inside a script tool.
	mcpInScript = regexp.MustCompile(`tools\.mcp__(?:ctx|kae)__(\w+)\s*\(`)
	// cliCommand finds a shell command that *is* a kae search, not one that
	// merely mentions it. The command must start with the binary (after an
	// optional `cd dir &&`), because agents working on kae itself write
	// "kae search" into READMEs and heredocs all the time, and those are not
	// uses. Both Claude Code ("command") and Codex ("cmd") spellings.
	cliCommand = regexp.MustCompile(`"(?:command|cmd)"\s*:\s*"(?:cd [^;&"]+(?:&&|;)\s*)?(?:ctx|kae)(?:\.exe)? (?:search|notes)\b`)
)

// callsIn returns the kae tools one tool_call message invoked, by short name
// (no mcp__ctx__ prefix). A script can call several at once.
func callsIn(toolName, content string) []string {
	for _, prefix := range []string{"mcp__kae__", "mcp__ctx__"} {
		if strings.HasPrefix(toolName, prefix) {
			return []string{strings.TrimPrefix(toolName, prefix)}
		}
	}
	var out []string
	if scriptTools[toolName] {
		for _, m := range mcpInScript.FindAllStringSubmatch(content, -1) {
			out = append(out, m[1])
		}
	}
	if shellTools[toolName] && cliCommand.MatchString(content) {
		out = append(out, "cli")
	}
	return out
}

// kaeName matches text that asks for kae by name. The patterns come from
// reading real turns, not from guessing:
//
//   - "search context" and "context search", with the typos people actually
//     make ("seach context", "search recent context", "search claude code
//     context");
//   - kae, kaectx, or a tool name;
//   - "ctx" used as a word in a sentence: followed by another word, by 's, or
//     ending the turn. ctx is also the conventional name of a Go context
//     variable, where it is followed by punctuation (ctx, ctx. ctx) ctx :=),
//     so pasted Go code does not count. The one Go shape that looks like
//     prose, the parameter `ctx context.Context`, is removed first by
//     goContextParam.
var kaeName = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`\bkae(?:ctx)?\b`,
	`mcp__(?:ctx|kae)__`,
	`\b(?:search_context|search_notes|recent_sessions|sessions_touching|get_session|get_chunk|get_handoff|get_brief|explain_file|save_note|checkpoint_status|feedback_status)\b`,
	`\bs[a-z]{2,6}ch(?:ed|ing)?\s+(?:[\w-]+\s+){0,3}context\b`,
	`\bcontext\s+search`,
	`(?:^|[\s"'])ctx(?:'s\b|\s+[a-z#"']|[?!.]?\s*$)`,
	`\bhandoff note\b`,
}, "|"))

var goContextParam = regexp.MustCompile(`(?i)\bctx\s+context\.\w+`)

// kaeMention returns the part of text that names kae, with a little of what
// surrounds it, or "" when nothing does. The fragment is what a person
// checking the rule needs to see: a match deep inside a pasted transcript
// looks very different from one in the user's own first sentence.
func kaeMention(text string) string {
	text = goContextParam.ReplaceAllString(text, " ")
	loc := kaeName.FindStringIndex(text)
	if loc == nil {
		return ""
	}
	const around = 40
	from, to := loc[0]-around, loc[1]+around
	if from < 0 {
		from = 0
	}
	if to > len(text) {
		to = len(text)
	}
	// Cutting by bytes can split a multi-byte character; ToValidUTF8 drops
	// the broken halves at the two ends.
	return strings.ToValidUTF8(text[from:to], "")
}

func namesKae(text string) bool { return kaeMention(text) != "" }

// asksAboutSessions matches a turn that points at earlier work in so many
// words ("which session did this", "continue where we left off") without
// naming the tool. It splits the unprompted exchanges in two: those where
// the user asked a history question and the agent knew kae was the way to
// answer it, and those where the agent consulted kae on its own reading of
// an ordinary task.
var asksAboutSessions = regexp.MustCompile(`(?i)\b(?:sess+ions?|transcripts?|hand-?offs?|left off|(?:previous|earlier|last|other) (?:conversation|chat|thread)s?)\b`)

// turnKind sorts a role=user message into what it really is. The log files
// put several things under "user" that no person typed.
type turnKind int

const (
	turnReal    turnKind = iota // a request with content of its own
	turnNudge                   // "continue", "yes": points back at an earlier request
	turnSummary                 // a compaction summary: the real request is gone
	turnNoise                   // harness text such as "[Request interrupted by user]"
)

func kindOfTurn(content string) turnKind {
	text := strings.TrimSpace(content)
	head := text
	if len(head) > 800 {
		head = head[:800]
	}
	switch {
	case strings.HasPrefix(text, "[Request interrupted"):
		return turnNoise
	case strings.Contains(head, "This session is being continued from a previous conversation"):
		return turnSummary
	}
	if isNudge(text) {
		return turnNudge
	}
	return turnReal
}

// nudgeWords is the vocabulary of a turn that only says "carry on". A turn
// made of nothing else carries no request of its own: whatever it set in
// motion was asked for earlier. Length alone is not the test. "rename the
// helper" is as short as "go ahead", but it is a new task, and a retrieval
// made during it must be judged on that task and not on an older request.
var nudgeWords = map[string]bool{
	"continue": true, "resume": true, "proceed": true, "go": true, "ahead": true, "on": true,
	"carry": true, "keep": true, "going": true, "yes": true, "y": true, "yep": true, "yeah": true,
	"ok": true, "okay": true, "sure": true, "please": true, "do": true, "it": true, "that": true,
	"and": true, "then": true, "now": true, "complete": true, "finish": true, "with": true,
	"alright": true, "fine": true, "good": true, "great": true, "thanks": true, "lets": true, "let's": true,
}

func isNudge(text string) bool {
	words := strings.Fields(strings.ToLower(text))
	if len(words) == 0 || len(words) > 5 {
		return false
	}
	for _, w := range words {
		if !nudgeWords[strings.Trim(w, ".,!?…")] {
			return false
		}
	}
	return true
}

// message is the slice of a messages row the classifier needs.
type message struct {
	seq      int
	role     string
	kind     string
	toolName string
	content  string
	at       string
}

// exchange is one counted unit: a user turn in which the agent made at least
// one retrieval call.
type exchange struct {
	SessionID string
	Agent     string
	TurnSeq   int    // seq of the user turn that opened the exchange; -1 if none
	CallSeq   int    // seq of the first retrieval call
	At        string // time of that call, falling back to the turn's
	Class     class
	Tools     []string // every kae tool called in the exchange, in order
	Turn      string   // the opening turn's text, for hand-checking
	// SessionStart is when the session began; loadExchanges fills it in.
	SessionStart string
	// Why is the text that named kae, for a prompted or instructed exchange.
	Why string
	// AsksAboutSessions is set on an unprompted exchange whose turn pointed
	// at earlier work without naming kae; see asksAboutSessions.
	AsksAboutSessions bool
	// Standing is set when instructions injected before the session's first
	// user turn named kae (Codex records AGENTS.md and its skills list there).
	// It qualifies "unprompted": the agent was not asked in this turn, but it
	// had been told in general. Claude Code does not log CLAUDE.md, so for it
	// this is always false and says nothing either way.
	Standing bool
}

// classifySession walks one session's messages in seq order and returns its
// counted exchanges.
func classifySession(sessionID, agent string, msgs []message) []exchange {
	var out []exchange

	// Turns seen so far, so a nudge can look back.
	type turn struct {
		seq     int
		kind    turnKind
		content string
	}
	var turns []turn
	standing := false

	// State of the exchange currently open.
	cur := -1             // index into turns; -1 before the first user turn
	injectedMention := "" // where a system event in this exchange named kae
	var open *exchange    // set once the exchange has a retrieval call

	flush := func() {
		if open != nil {
			out = append(out, *open)
			open = nil
		}
		injectedMention = ""
	}

	for _, m := range msgs {
		switch {
		case m.role == "user" && m.kind == "text":
			k := kindOfTurn(m.content)
			if k == turnNoise {
				// An interruption notice is not a new request; the exchange
				// it lands in carries on.
				continue
			}
			flush()
			turns = append(turns, turn{m.seq, k, m.content})
			cur = len(turns) - 1

		case m.kind == "event":
			if mention := kaeMention(m.content); mention != "" {
				if cur < 0 {
					standing = true
				} else if open == nil {
					// Only text injected *before* the first retrieval call
					// can have caused it.
					injectedMention = mention
				}
			}

		case m.kind == "tool_call":
			tools := callsIn(m.toolName, m.content)
			if len(tools) == 0 {
				continue
			}
			if open != nil {
				open.Tools = append(open.Tools, tools...)
				continue
			}
			entry := false
			for _, t := range tools {
				entry = entry || entryTools[t]
			}
			if !entry {
				continue
			}
			ex := exchange{SessionID: sessionID, Agent: agent, TurnSeq: -1, CallSeq: m.seq, At: m.at, Tools: tools, Standing: standing}
			ex.Class = classUnknown
			if cur >= 0 {
				ex.TurnSeq = turns[cur].seq
				ex.Turn = turns[cur].content
				// A nudge inherits the request before it: "search context for
				// X" followed by "continue" is still the user's doing. Walk
				// back to the nearest turn with content of its own.
				i := cur
				for i > 0 && turns[i].kind == turnNudge {
					i--
				}
				switch {
				case turns[i].kind == turnSummary:
					ex.Class = classUnknown
				case namesKae(turns[i].content):
					ex.Class, ex.Why = classPrompted, kaeMention(turns[i].content)
				case namesKae(turns[cur].content):
					ex.Class, ex.Why = classPrompted, kaeMention(turns[cur].content)
				case injectedMention != "":
					ex.Class, ex.Why = classInstructed, injectedMention
				default:
					ex.Class = classUnprompted
					ex.AsksAboutSessions = asksAboutSessions.MatchString(turns[i].content)
				}
			}
			open = &ex
		}
	}
	flush()
	return out
}

// loadExchanges reads every session that made a kae call and classifies it.
// It only runs SELECTs.
func loadExchanges(db *sql.DB) ([]exchange, error) {
	// Candidate sessions first, with a deliberately loose filter: any shell
	// or script call that mentions ctx or kae at all. callsIn alone decides
	// what is really a call, so the two can never disagree about a spelling
	// (kae.exe, say). idx_messages_tool covers the tool_name half; the LIKE
	// half scans shell calls only.
	rows, err := db.Query(`
		SELECT DISTINCT m.session_id, s.agent, COALESCE(s.started_at, '')
		FROM messages m JOIN sessions s ON s.id = m.session_id
		WHERE m.kind = 'tool_call' AND (
			m.tool_name LIKE 'mcp\_\_ctx\_\_%' ESCAPE '\' OR
			m.tool_name LIKE 'mcp\_\_kae\_\_%' ESCAPE '\' OR
			(m.tool_name IN ('Bash','PowerShell','exec','shell','run_command') AND
			 (m.content LIKE '%ctx%' OR m.content LIKE '%kae%')))
		ORDER BY m.session_id`)
	if err != nil {
		return nil, err
	}
	type sess struct{ id, agent, started string }
	var sessions []sess
	for rows.Next() {
		var s sess
		if err := rows.Scan(&s.id, &s.agent, &s.started); err != nil {
			rows.Close()
			return nil, err
		}
		sessions = append(sessions, s)
	}
	// Next returns false both when the rows run out and when reading one
	// fails; only Err tells them apart. Without this check a read error
	// would produce a confident report from part of the data.
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	var out []exchange
	for _, s := range sessions {
		// Only the rows the classifier reads: user turns, injected events,
		// and tool calls that could be kae's. Tool results and assistant
		// prose are most of a session's bytes and none of the signal.
		mrows, err := db.Query(`
			SELECT seq, role, kind, COALESCE(tool_name, ''), content, COALESCE(created_at, '')
			FROM messages
			WHERE session_id = ? AND (
				(role = 'user' AND kind = 'text') OR kind = 'event' OR
				(kind = 'tool_call' AND (
					tool_name LIKE 'mcp\_\_%' ESCAPE '\' OR
					tool_name IN ('Bash','PowerShell','exec','shell','run_command'))))
			ORDER BY seq`, s.id)
		if err != nil {
			return nil, err
		}
		var msgs []message
		for mrows.Next() {
			var m message
			if err := mrows.Scan(&m.seq, &m.role, &m.kind, &m.toolName, &m.content, &m.at); err != nil {
				mrows.Close()
				return nil, err
			}
			msgs = append(msgs, m)
		}
		if err := mrows.Err(); err != nil {
			mrows.Close()
			return nil, err
		}
		if err := mrows.Close(); err != nil {
			return nil, err
		}
		for _, ex := range classifySession(s.id, s.agent, msgs) {
			ex.SessionStart = s.started
			out = append(out, ex)
		}
	}
	return out, nil
}

// weekOf returns the Monday (UTC) of the week a timestamp falls in, as
// 2006-01-02, or "" when the timestamp cannot be read.
func weekOf(ts string) string {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return ""
	}
	t = t.UTC()
	// time.Weekday counts from Sunday = 0; shift so Monday = 0.
	back := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -back).Format("2006-01-02")
}

// sessionWeeks counts, per agent and week, the sessions a person started:
// those with at least one user turn. It is the denominator for "how many
// sessions used kae at all". The logs do not record whether kae was
// connected to a session, so this counts every session, connected or not.
func sessionWeeks(db *sql.DB) (map[string]map[string]int, error) {
	rows, err := db.Query(`
		SELECT s.agent, s.started_at FROM sessions s
		WHERE s.started_at IS NOT NULL AND EXISTS (
			SELECT 1 FROM messages m WHERE m.session_id = s.id AND m.role = 'user' AND m.kind = 'text')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]int{}
	for rows.Next() {
		var agent, started string
		if err := rows.Scan(&agent, &started); err != nil {
			return nil, err
		}
		w := weekOf(started)
		if w == "" {
			continue
		}
		if out[agent] == nil {
			out[agent] = map[string]int{}
		}
		out[agent][w]++
	}
	return out, rows.Err()
}

// tally is one row of the report: an agent in a week, or an agent overall.
type tally struct {
	Sessions     int // sessions started (denominator)
	KaeSessions  int // of those sessions, the ones with a counted exchange
	Prompted     int
	Instructed   int
	Unprompted   int
	Unknown      int
	StandingOnly int // unprompted exchanges in sessions whose opening instructions named kae
	AskedHistory int // unprompted exchanges whose turn asked about a session or earlier work
	Calls        int // every kae call in the counted exchanges
}

// unpromptedShare is unprompted over the exchanges whose cause is known.
func (t tally) unpromptedShare() (float64, bool) {
	known := t.Prompted + t.Instructed + t.Unprompted
	if known == 0 {
		return 0, false
	}
	return float64(t.Unprompted) / float64(known), true
}

func (t *tally) add(ex exchange) {
	switch ex.Class {
	case classPrompted:
		t.Prompted++
	case classInstructed:
		t.Instructed++
	case classUnprompted:
		t.Unprompted++
		if ex.Standing {
			t.StandingOnly++
		}
		if ex.AsksAboutSessions {
			t.AskedHistory++
		}
	default:
		t.Unknown++
	}
	t.Calls += len(ex.Tools)
}

// summarise groups exchanges by agent and week.
//
// Two clocks are in play and they must not be mixed. Exchange counts go in
// the week the call was made. Both session counts go in the week the session
// started, so "used kae" is always a subset of "sessions" in the same row: a
// session that starts on a Sunday and first searches on the Monday belongs,
// for both columns, to the week it started in.
//
// Weeks before the first session that ever used kae are left out: kae was
// not there to be used.
func summarise(exs []exchange, sessions map[string]map[string]int) (agents []string, weeks map[string][]string, byWeek map[string]map[string]*tally, total map[string]*tally) {
	byWeek = map[string]map[string]*tally{}
	total = map[string]*tally{}
	seen := map[string]bool{} // session already counted as a kae session
	first := map[string]string{}
	get := func(agent, week string) *tally {
		if byWeek[agent] == nil {
			byWeek[agent] = map[string]*tally{}
			total[agent] = &tally{}
		}
		if byWeek[agent][week] == nil {
			byWeek[agent][week] = &tally{}
		}
		return byWeek[agent][week]
	}
	for _, ex := range exs {
		w := weekOf(ex.At)
		if w == "" {
			w = "unknown"
		}
		t := get(ex.Agent, w)
		t.add(ex)
		total[ex.Agent].add(ex)
		if !seen[ex.SessionID] {
			seen[ex.SessionID] = true
			// A session with no readable start time is in neither session
			// column: sessionWeeks could not place it either.
			if sw := weekOf(ex.SessionStart); sw != "" {
				get(ex.Agent, sw).KaeSessions++
				total[ex.Agent].KaeSessions++
				if first[ex.Agent] == "" || sw < first[ex.Agent] {
					first[ex.Agent] = sw
				}
			}
		}
	}
	weeks = map[string][]string{}
	for agent := range byWeek {
		agents = append(agents, agent)
		for w, n := range sessions[agent] {
			if first[agent] != "" && w >= first[agent] {
				get(agent, w).Sessions = n
				total[agent].Sessions += n
			}
		}
		for w := range byWeek[agent] {
			weeks[agent] = append(weeks[agent], w)
		}
		sort.Strings(weeks[agent])
	}
	sort.Strings(agents)
	return agents, weeks, byWeek, total
}
