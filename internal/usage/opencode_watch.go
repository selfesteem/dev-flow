package usage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

// Session watch for opencode (design doc 31).
//
// `opencode run` can stay alive without printing anything after the opencode
// server gave up on a session (e.g. every provider in the plugin's fallback
// chain hit its quota). The server still records the failure in opencode.db, so
// dev-flow polls it to notice the stuck run.

// FailureKind classifies a terminal provider failure.
type FailureKind string

const (
	FailureUsage    FailureKind = "usage"
	FailureCapacity FailureKind = "capacity"
)

// SessionFailure is a failed idle record that ended an opencode session.
type SessionFailure struct {
	Kind    FailureKind
	Type    string    // error.type, e.g. "provider.free-limit"
	Status  int       // error.status (0 if absent)
	Message string    // error.message
	At      time.Time // time_created of the failed idle message
}

// Line returns a normalized text that the existing detectors
// (workflow.DetectUsageLimitPhrase / DetectCapacityError) recognize.
func (f SessionFailure) Line() string {
	if f.Kind == FailureCapacity {
		return fmt.Sprintf("unavailable (code 503) (opencode %s): %s", f.Type, f.Message)
	}
	return fmt.Sprintf("usage limit reached (opencode %s, status %d): %s", f.Type, f.Status, f.Message)
}

// ErrOpenCodeWatchUnsupported means the database is not the opencode 2.x layout.
var ErrOpenCodeWatchUnsupported = errors.New("opencode.db schema not supported for session watch")

// sessionCreatedSlack admits sessions created slightly before the recorded run start.
const sessionCreatedSlack = 5 * time.Second

type idleData struct {
	Outcome string `json:"outcome"`
	Error   *struct {
		Type    string `json:"type"`
		Status  int    `json:"status"`
		Message string `json:"message"`
	} `json:"error"`
}

func classifyFailure(typ string, status int) FailureKind {
	switch {
	case typ == "provider.quota" || typ == "provider.free-limit" || typ == "provider.rate-limit" || status == 429:
		return FailureUsage
	case status == 503 || status == 529 || strings.Contains(typ, "overload") || strings.Contains(typ, "unavailable"):
		return FailureCapacity
	}
	return ""
}

// DetectStuckOpenCodeFailure looks at sessions in cwd created since the run
// started. It reports a failure when some session's last message is a failed
// idle caused by quota/capacity and no watched session has recorded anything for
// at least grace. Returns (nil, nil) when nothing terminal is found.
func DetectStuckOpenCodeFailure(dbPath, cwd string, since, now time.Time, grace time.Duration) (*SessionFailure, error) {
	if dbPath == "" {
		return nil, errors.New("opencode data path unknown")
	}
	if _, err := os.Stat(dbPath); err != nil {
		return nil, errors.New("opencode.db 없음")
	}
	dsn := (&url.URL{Scheme: "file", Path: dbPath, RawQuery: "mode=ro&_pragma=busy_timeout(3000)"}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	schema, err := detectOpenCodeSchema(db)
	if err != nil {
		return nil, err
	}
	if schema.name != openCodeSchemaV2.name {
		return nil, ErrOpenCodeWatchUnsupported
	}

	cwds := cwdCandidates(cwd)
	rows, err := db.Query(`SELECT m.session_id, COALESCE(s.parent_id, ''), m.type, m.seq, m.time_created, MAX(m.time_created, COALESCE(m.time_updated, 0)), m.data
		FROM session_message m JOIN session_v2 s ON s.id = m.session_id
		WHERE (s.directory = ? OR s.directory = ?) AND s.time_created >= ?
		ORDER BY m.session_id, m.seq`,
		cwds[0], cwds[len(cwds)-1], since.Add(-sessionCreatedSlack).UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("opencode.db query: %w", err)
	}
	defer rows.Close()

	type lastMsg struct {
		root    bool
		typ     string
		created int64
		data    string
	}
	last := map[string]lastMsg{}
	var latest int64
	for rows.Next() {
		var sid, parent, typ, data string
		var seq, created, touched int64
		if err := rows.Scan(&sid, &parent, &typ, &seq, &created, &touched, &data); err != nil {
			return nil, fmt.Errorf("opencode.db scan: %w", err)
		}
		last[sid] = lastMsg{root: parent == "", typ: typ, created: created, data: data} // ordered by seq
		// A long tool call updates its row instead of adding one, so time_updated is activity too.
		if touched > latest {
			latest = touched
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("opencode.db rows: %w", err)
	}
	if len(last) == 0 || now.Sub(time.UnixMilli(latest)) < grace {
		return nil, nil
	}

	var found *SessionFailure
	for _, lm := range last {
		// A subagent (child) session running out of quota does not end the run;
		// only a failed root session does.
		if !lm.root || lm.typ != "idle" {
			continue
		}
		var d idleData
		if json.Unmarshal([]byte(lm.data), &d) != nil || d.Outcome != "failed" || d.Error == nil {
			continue
		}
		kind := classifyFailure(d.Error.Type, d.Error.Status)
		if kind == "" {
			continue
		}
		at := time.UnixMilli(lm.created)
		if found == nil || at.After(found.At) {
			found = &SessionFailure{Kind: kind, Type: d.Error.Type, Status: d.Error.Status, Message: d.Error.Message, At: at}
		}
	}
	return found, nil
}
