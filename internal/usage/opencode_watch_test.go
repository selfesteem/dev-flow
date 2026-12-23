package usage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var watchStart = time.UnixMilli(1797405784000)

type watchDB struct {
	t   *testing.T
	db  *sql.DB
	cwd string
	seq map[string]int
}

func newWatchDB(t *testing.T) (string, *watchDB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, parent_id TEXT, directory TEXT, time_created INTEGER)`,
		`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, time_updated INTEGER, data TEXT)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return path, &watchDB{t: t, db: db, cwd: t.TempDir(), seq: map[string]int{}}
}

func (w *watchDB) session(id, parent, dir string, created time.Time) {
	w.t.Helper()
	var p any
	if parent != "" {
		p = parent
	}
	if _, err := w.db.Exec(`INSERT INTO session_v2 VALUES (?, ?, ?, ?)`, id, p, dir, created.UnixMilli()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *watchDB) msg(session, typ string, at time.Time, data string) {
	w.t.Helper()
	w.msgUpdated(session, typ, at, at, data)
}

func (w *watchDB) msgUpdated(session, typ string, at, updated time.Time, data string) {
	w.t.Helper()
	w.seq[session]++
	id := session + "_" + time.Duration(w.seq[session]).String()
	if _, err := w.db.Exec(`INSERT INTO session_message VALUES (?, ?, ?, ?, ?, ?, ?)`, id, session, typ, w.seq[session], at.UnixMilli(), updated.UnixMilli(), data); err != nil {
		w.t.Fatal(err)
	}
}

func failedIdle(typ string, status int, message string) string {
	s := `{"outcome":"failed","error":{"type":"` + typ + `","message":"` + message + `"`
	if status != 0 {
		s += `,"status":` + itoa(status)
	}
	return s + `}}`
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

const grace = 60 * time.Second

func TestStuckFailureDetectsTerminalQuota(t *testing.T) {
	path, w := newWatchDB(t)
	w.session("s1", "", w.cwd, watchStart.Add(time.Second))
	w.msg("s1", "assistant", watchStart.Add(10*time.Minute), `{}`)
	failAt := watchStart.Add(44 * time.Minute)
	w.msg("s1", "idle", failAt, failedIdle("provider.free-limit", 429, "Free usage limit reached."))

	f, err := DetectStuckOpenCodeFailure(path, w.cwd, watchStart, failAt.Add(61*time.Second), grace)
	if err != nil || f == nil {
		t.Fatalf("f=%v err=%v, want detection", f, err)
	}
	if f.Kind != FailureUsage || f.Type != "provider.free-limit" || f.Status != 429 {
		t.Errorf("failure = %+v", f)
	}
	if want := "usage limit reached (opencode provider.free-limit, status 429): Free usage limit reached."; f.Line() != want {
		t.Errorf("Line() = %q, want %q", f.Line(), want)
	}
	if !f.At.Equal(failAt) {
		t.Errorf("At = %v, want %v", f.At, failAt)
	}
}

func TestStuckFailureGraceNotElapsed(t *testing.T) {
	path, w := newWatchDB(t)
	w.session("s1", "", w.cwd, watchStart.Add(time.Second))
	failAt := watchStart.Add(44 * time.Minute)
	w.msg("s1", "idle", failAt, failedIdle("provider.free-limit", 429, "x"))

	f, err := DetectStuckOpenCodeFailure(path, w.cwd, watchStart, failAt.Add(59*time.Second), grace)
	if err != nil || f != nil {
		t.Fatalf("f=%v err=%v, want nil", f, err)
	}
}

func TestStuckFailureIgnoresResumedSession(t *testing.T) {
	path, w := newWatchDB(t)
	w.session("s1", "", w.cwd, watchStart.Add(time.Second))
	failAt := watchStart.Add(33 * time.Minute)
	w.msg("s1", "idle", failAt, failedIdle("provider.quota", 429, "Usage limit reached for 5 hour."))
	w.msg("s1", "synthetic", failAt.Add(25*time.Millisecond), `{}`)
	w.msg("s1", "compaction", failAt.Add(5*time.Second), `{}`)

	f, err := DetectStuckOpenCodeFailure(path, w.cwd, watchStart, watchStart.Add(40*time.Minute), grace)
	if err != nil || f != nil {
		t.Fatalf("f=%v err=%v, want nil (session resumed)", f, err)
	}
}

func TestStuckFailureIgnoresSessionsBeforeStart(t *testing.T) {
	for _, tc := range []struct {
		name    string
		created time.Duration
		want    bool
	}{
		{"10s before start", -10 * time.Second, false},
		{"3s before start (slack)", -3 * time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, w := newWatchDB(t)
			w.session("s1", "", w.cwd, watchStart.Add(tc.created))
			failAt := watchStart.Add(time.Minute)
			w.msg("s1", "idle", failAt, failedIdle("provider.quota", 429, "x"))
			f, err := DetectStuckOpenCodeFailure(path, w.cwd, watchStart, failAt.Add(2*time.Minute), grace)
			if err != nil || (f != nil) != tc.want {
				t.Fatalf("f=%v err=%v, want detected=%v", f, err, tc.want)
			}
		})
	}
}

func TestStuckFailureIgnoresOtherDirectory(t *testing.T) {
	path, w := newWatchDB(t)
	w.session("s1", "", filepath.Join(w.cwd, "other"), watchStart.Add(time.Second))
	failAt := watchStart.Add(time.Minute)
	w.msg("s1", "idle", failAt, failedIdle("provider.quota", 429, "x"))
	f, err := DetectStuckOpenCodeFailure(path, w.cwd, watchStart, failAt.Add(2*time.Minute), grace)
	if err != nil || f != nil {
		t.Fatalf("f=%v err=%v, want nil", f, err)
	}
}

func TestStuckFailureActivityInOtherSessionBlocks(t *testing.T) {
	path, w := newWatchDB(t)
	w.session("parent", "", w.cwd, watchStart.Add(time.Second))
	w.session("child", "parent", w.cwd, watchStart.Add(2*time.Second))
	failAt := watchStart.Add(time.Minute)
	w.msg("parent", "idle", failAt, failedIdle("provider.quota", 429, "x"))
	now := failAt.Add(5 * time.Minute)
	w.msg("child", "assistant", now.Add(-10*time.Second), `{}`)

	f, err := DetectStuckOpenCodeFailure(path, w.cwd, watchStart, now, grace)
	if err != nil || f != nil {
		t.Fatalf("f=%v err=%v, want nil (parent still active)", f, err)
	}
}

func TestStuckFailureCapacityAndIgnoredTypes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		data   string
		want   FailureKind
		inLine string
	}{
		{"503", failedIdle("provider.unknown", 503, "busy"), FailureCapacity, "unavailable (code 503)"},
		{"compaction", failedIdle("compaction.failed", 0, "x"), "", ""},
		{"unknown", failedIdle("unknown", 0, "Directory not found"), "", ""},
		{"succeeded", `{"outcome":"succeeded"}`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, w := newWatchDB(t)
			w.session("s1", "", w.cwd, watchStart.Add(time.Second))
			failAt := watchStart.Add(time.Minute)
			w.msg("s1", "idle", failAt, tc.data)
			f, err := DetectStuckOpenCodeFailure(path, w.cwd, watchStart, failAt.Add(2*time.Minute), grace)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if f != nil {
					t.Fatalf("f=%+v, want nil", f)
				}
				return
			}
			if f == nil || f.Kind != tc.want || !strings.Contains(f.Line(), tc.inLine) {
				t.Fatalf("f=%+v, want kind %s with %q", f, tc.want, tc.inLine)
			}
		})
	}
}

func TestStuckFailureUnsupportedSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`CREATE TABLE session (id TEXT)`, `CREATE TABLE message (id TEXT)`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	if _, err := DetectStuckOpenCodeFailure(path, t.TempDir(), watchStart, watchStart, grace); !errors.Is(err, ErrOpenCodeWatchUnsupported) {
		t.Errorf("err = %v, want ErrOpenCodeWatchUnsupported", err)
	}
	if _, err := DetectStuckOpenCodeFailure(filepath.Join(t.TempDir(), "missing.db"), t.TempDir(), watchStart, watchStart, grace); err == nil {
		t.Error("missing db: err = nil")
	}
}

// Review C1: a subagent (child) session that ran out of quota does not end the run.
func TestStuckFailureIgnoresChildSessionFailure(t *testing.T) {
	path, w := newWatchDB(t)
	w.session("parent", "", w.cwd, watchStart.Add(time.Second))
	w.session("child", "parent", w.cwd, watchStart.Add(2*time.Second))
	failAt := watchStart.Add(time.Minute)
	w.msg("child", "idle", failAt, failedIdle("provider.free-limit", 429, "x"))
	w.msg("parent", "assistant", failAt.Add(time.Second), `{}`)
	f, err := DetectStuckOpenCodeFailure(path, w.cwd, watchStart, failAt.Add(30*time.Minute), grace)
	if err != nil || f != nil {
		t.Fatalf("f=%v err=%v, want nil (child failure only)", f, err)
	}
}

// Review C1: a long tool call updates the existing row instead of creating one;
// time_updated counts as activity.
func TestStuckFailureLongToolCallCountsAsActivity(t *testing.T) {
	path, w := newWatchDB(t)
	w.session("s1", "", w.cwd, watchStart.Add(time.Second))
	w.session("s2", "", w.cwd, watchStart.Add(2*time.Second))
	failAt := watchStart.Add(time.Minute)
	w.msg("s1", "idle", failAt, failedIdle("provider.quota", 429, "x"))
	now := failAt.Add(10 * time.Minute)
	w.msgUpdated("s2", "assistant", failAt.Add(-time.Minute), now.Add(-5*time.Second), `{}`)
	f, err := DetectStuckOpenCodeFailure(path, w.cwd, watchStart, now, grace)
	if err != nil || f != nil {
		t.Fatalf("f=%v err=%v, want nil (row updated 5s ago)", f, err)
	}
}
