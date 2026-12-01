// Copyright 2026 Dan Gyinaye Poku
// SPDX-License-Identifier: Apache-2.0

// Command unprompted is a read-only development tool for issue #97. It
// measures how often agents consult kae on their own against how often the
// user had to ask, per agent and per week, from the sessions kae has already
// ingested. It is the baseline for judging a change to the server
// instructions or tool descriptions: reword them, wait, run this again.
//
//	go run -tags sqlite_fts5 ./scripts/unprompted -db /path/to/copy-of-kae.db
//
// The report on stdout holds counts only and is fit to post. -detail FILE
// also writes every counted exchange with the opening words of its user
// turn, for checking the rule by hand; that file holds real conversation
// text and is private to the machine it was made on.
//
// The database is opened with mode=ro and the file's size and modification
// time are checked before and after. Run it against a copy: the daemon
// writes to the live database, which makes that check fail.
package main

import (
	"database/sql"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	// Imported for its init, which registers the SQLite driver.
	_ "github.com/danPoku/kaectx/internal/store"
)

func main() {
	dbPath := flag.String("db", "", "path to a copy of kae.db (opened read-only)")
	detail := flag.String("detail", "", "also write every counted exchange to this file (private: holds conversation text)")
	flag.Parse()
	if *dbPath == "" {
		fmt.Fprintln(os.Stderr, "usage: go run -tags sqlite_fts5 ./scripts/unprompted -db PATH [-detail FILE]")
		os.Exit(2)
	}
	if err := run(*dbPath, *detail, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "unprompted:", err)
		os.Exit(1)
	}
}

// openReadOnly opens the database so that SQLite itself refuses any write.
func openReadOnly(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", "file:"+filepath.ToSlash(abs)+"?mode=ro&_busy_timeout=5000")
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func run(dbPath, detailPath string, w io.Writer) error {
	before, err := os.Stat(dbPath)
	if err != nil {
		return err
	}
	// mode=ro stops SQLite writing to the database. It does not stop this
	// program overwriting the same file as its detail output, which would
	// destroy the database after the "unchanged" check had already passed.
	// SameFile compares what the two paths point at, so a symlink or hard
	// link to the database is caught as well as the same path spelled twice.
	if detailPath != "" {
		if existing, err := os.Stat(detailPath); err == nil && os.SameFile(before, existing) {
			return fmt.Errorf("-detail names the database file itself; choose another path")
		}
	}
	db, err := openReadOnly(dbPath)
	if err != nil {
		return err
	}
	exs, err := loadExchanges(db)
	var sessions map[string]map[string]int
	if err == nil {
		sessions, err = sessionWeeks(db)
	}
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	after, err := os.Stat(dbPath)
	if err != nil {
		return err
	}
	unchanged := before.Size() == after.Size() && before.ModTime().Equal(after.ModTime())

	writeReport(w, exs, sessions)
	fmt.Fprintf(w, "\nDatabase file unchanged by this run (size and modification time): %v\n", unchanged)
	if detailPath != "" {
		if err := writeDetail(detailPath, exs); err != nil {
			return err
		}
	}
	if !unchanged {
		return fmt.Errorf("the database file changed during the run; if it is the live database, run against a copy")
	}
	return nil
}

func pct(t tally) string {
	share, ok := t.unpromptedShare()
	if !ok {
		return "n/a"
	}
	return fmt.Sprintf("%.0f%%", share*100)
}

func writeReport(w io.Writer, exs []exchange, sessions map[string]map[string]int) {
	agents, weeks, byWeek, total := summarise(exs, sessions)
	fmt.Fprintln(w, "## Unprompted use of kae")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "An exchange is one user turn and the agent's work until the next. It is counted when the agent made a retrieval call in it (a search, a session or note read), and classed by what came before that call:")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "- prompted: the user's turn named kae (\"search context\", ctx, a tool name).")
	fmt.Fprintln(w, "- instructed: a skill body or another agent's message in the exchange named it.")
	fmt.Fprintln(w, "- unprompted: nothing in the exchange named it.")
	fmt.Fprintln(w, "- unknown: the turn is a compaction summary, so the request is not in the log.")
	fmt.Fprintln(w)
	if len(agents) == 0 {
		fmt.Fprintln(w, "No kae calls found.")
		return
	}
	fmt.Fprintln(w, "| Agent | Sessions | Used kae | Exchanges | Prompted | Instructed | Unprompted | Unknown | Unprompted share | kae calls |")
	fmt.Fprintln(w, "|---|---|---|---|---|---|---|---|---|---|")
	for _, a := range agents {
		t := *total[a]
		fmt.Fprintf(w, "| %s | %d | %d | %d | %d | %d | %d | %d | %s | %d |\n", a, t.Sessions, t.KaeSessions,
			t.Prompted+t.Instructed+t.Unprompted+t.Unknown, t.Prompted, t.Instructed, t.Unprompted, t.Unknown, pct(t), t.Calls)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Sessions are those a person started from the week of the agent's first kae call. The logs do not record whether kae was connected to a session, so this is every session, not only connected ones. Unprompted share is unprompted over the exchanges whose cause is known.")
	for _, a := range agents {
		if t := total[a]; t.Unprompted > 0 {
			fmt.Fprintf(w, "\n%s: in %d of the %d unprompted exchanges the user asked about a session or earlier work without naming kae; in the other %d the agent consulted kae on its own reading of the task.\n", a, t.AskedHistory, t.Unprompted, t.Unprompted-t.AskedHistory)
		}
		if n := total[a].StandingOnly; n > 0 {
			fmt.Fprintf(w, "\n%s: %d of the %d unprompted exchanges were in sessions whose opening instructions named kae. The agent was not asked in that turn, but it had been told in general.\n", a, n, total[a].Unprompted)
		}
	}
	for _, a := range agents {
		fmt.Fprintf(w, "\n### %s, by week\n\n", a)
		fmt.Fprintln(w, "| Week of | Sessions | Used kae | Prompted | Instructed | Unprompted | Unknown | Unprompted share |")
		fmt.Fprintln(w, "|---|---|---|---|---|---|---|---|")
		for _, wk := range weeks[a] {
			t := *byWeek[a][wk]
			fmt.Fprintf(w, "| %s | %d | %d | %d | %d | %d | %d | %s |\n", wk, t.Sessions, t.KaeSessions, t.Prompted, t.Instructed, t.Unprompted, t.Unknown, pct(t))
		}
	}
}

// writeDetail writes one tab-separated line per counted exchange, with the
// first 300 characters of its opening turn on one line.
func writeDetail(path string, exs []exchange) error {
	var b strings.Builder
	b.WriteString("n\tclass\tagent\tsession\tturn_seq\tcall_seq\tat\tstanding\tasks_history\ttools\twhy\tturn\n")
	for i, ex := range exs {
		turn := strings.Join(strings.Fields(ex.Turn), " ")
		if r := []rune(turn); len(r) > 300 {
			turn = string(r[:300]) + "…"
		}
		why := strings.Join(strings.Fields(ex.Why), " ")
		fmt.Fprintf(&b, "%d\t%s\t%s\t%s\t%d\t%d\t%s\t%v\t%v\t%s\t%s\t%s\n", i+1, ex.Class, ex.Agent, ex.SessionID, ex.TurnSeq, ex.CallSeq, ex.At, ex.Standing, ex.AsksAboutSessions, strings.Join(ex.Tools, ","), why, turn)
	}
	// Written to a new private file and then moved into place. Writing
	// straight to path would keep the permissions of a file already there:
	// the mode passed to WriteFile only applies when it creates the file, so
	// an old world-readable detail.tsv would stay world-readable with fresh
	// conversation text in it. CreateTemp always makes its file 0600.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".unprompted-detail-*")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(b.String())
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
