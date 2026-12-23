package usage

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var base = time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

func claudeLineJSON(ts time.Time, cwd, msgID, reqID, model string, in, out, cw, cr int64, side bool) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"cwd":%q,"requestId":%q,"sessionId":"s1","isSidechain":%t,"message":{"id":%q,"model":%q,"usage":{"input_tokens":%d,"output_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d}}}`,
		ts.Format(time.RFC3339Nano), cwd, reqID, side, msgID, model, in, out, cw, cr)
}

func writeClaudeFixture(t *testing.T, root, cwd string) {
	t.Helper()
	dir := filepath.Join(root, ClaudeProjectDirName(cwd))
	if err := os.MkdirAll(filepath.Join(dir, "sess", "subagents"), 0o755); err != nil {
		t.Fatal(err)
	}
	main := strings.Join([]string{
		`{"type":"user","timestamp":"2026-01-02T09:00:01Z","cwd":"` + cwd + `"}`,
		claudeLineJSON(base.Add(2*time.Second), cwd, "m1", "r1", "claude-opus-5-5", 10, 100, 1000, 0, false),
		// 같은 응답의 두 번째 콘텐츠 블록 — 중복 제거 대상
		claudeLineJSON(base.Add(2*time.Second), cwd, "m1", "r1", "claude-opus-5-5", 10, 100, 1000, 0, false),
		claudeLineJSON(base.Add(5*time.Second), cwd, "m2", "r2", "claude-opus-5-5", 5, 50, 0, 2000, false),
		// 구간 밖
		claudeLineJSON(base.Add(time.Hour), cwd, "m3", "r3", "claude-opus-5-5", 999, 999, 999, 999, false),
		// 인증 실패 등 가짜 응답
		claudeLineJSON(base.Add(3*time.Second), cwd, "m4", "", "<synthetic>", 0, 0, 0, 0, false),
		// 다른 cwd
		claudeLineJSON(base.Add(3*time.Second), "/other", "m5", "r5", "claude-opus-5-5", 7, 7, 7, 7, false),
		"not json",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "sess.jsonl"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := claudeLineJSON(base.Add(4*time.Second), cwd, "m6", "r6", "claude-haiku-5-5", 1, 2, 3, 4, true) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "sess", "subagents", "agent-a.jsonl"), []byte(sub), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeProjectDirName(t *testing.T) {
	if got := ClaudeProjectDirName("/tmp/ct/a.b"); got != "-tmp-ct-a-b" {
		t.Fatalf("got %q", got)
	}
}

func TestCollectClaude(t *testing.T) {
	root := t.TempDir()
	cwd := "/work/my.proj"
	writeClaudeFixture(t, root, cwd)
	w := []Window{{Start: base, End: base.Add(time.Minute)}}
	got, err := CollectClaude([]string{root}, cwd, w)
	if err != nil {
		t.Fatal(err)
	}
	if got.Input != 16 || got.Output != 152 || got.CacheWrite != 1003 || got.CacheRead != 2004 || got.Calls != 3 {
		t.Fatalf("unexpected totals: %+v", got)
	}
	if got.SubagentSessions != 1 || !got.Models["claude-opus-5-5"] || !got.Models["claude-haiku-5-5"] || got.Models["<synthetic>"] {
		t.Fatalf("unexpected subagents/models: %+v", got)
	}
}

func TestCollectClaudeMissingDir(t *testing.T) {
	_, err := CollectClaude([]string{t.TempDir()}, "/nope", []Window{{Start: base, End: base.Add(time.Minute)}})
	if err == nil {
		t.Fatal("expected error for missing project dir")
	}
}

func writeOpenCodeFixture(t *testing.T, path, cwd string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		"CREATE TABLE session (id text PRIMARY KEY, parent_id text, directory text NOT NULL)",
		"CREATE TABLE message (id text PRIMARY KEY, session_id text NOT NULL, time_created integer NOT NULL, time_updated integer NOT NULL, data text NOT NULL)",
		fmt.Sprintf("INSERT INTO session VALUES ('ses_main', NULL, %q), ('ses_sub', 'ses_main', %q), ('ses_other', NULL, '/other')", cwd, cwd),
	}
	ms := base.UnixMilli()
	asst := func(in, out, reason, cr, cw int64, cost float64) string {
		return fmt.Sprintf(`{"role":"assistant","modelID":"glm-5.3","providerID":"zai","cost":%g,"tokens":{"input":%d,"output":%d,"reasoning":%d,"cache":{"read":%d,"write":%d}}}`, cost, in, out, reason, cr, cw)
	}
	rows := []struct {
		id, sess string
		at       int64
		data     string
	}{
		{"u1", "ses_main", ms + 1000, `{"role":"user"}`},
		{"a1", "ses_main", ms + 2000, asst(100, 10, 5, 1000, 50, 0.01)},
		{"a2", "ses_sub", ms + 3000, asst(20, 2, 0, 200, 0, 0)},
		{"a3", "ses_main", ms + 4000, asst(0, 0, 0, 0, 0, 0)}, // 오류 응답
		{"a4", "ses_other", ms + 2000, asst(9, 9, 9, 9, 9, 9)},
		{"a5", "ses_main", ms + 3_600_000, asst(9, 9, 9, 9, 9, 9)},
	}
	for _, r := range rows {
		stmts = append(stmts, fmt.Sprintf("INSERT INTO message VALUES (%q, %q, %d, %d, '%s')", r.id, r.sess, r.at, r.at, r.data))
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func TestCollectOpenCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.db")
	cwd := "/work/proj"
	writeOpenCodeFixture(t, path, cwd)
	got, err := CollectOpenCode(path, cwd, []Window{{Start: base, End: base.Add(time.Minute)}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Input != 120 || got.Output != 12 || got.Reasoning != 5 || got.CacheRead != 1200 || got.CacheWrite != 50 || got.Calls != 2 {
		t.Fatalf("unexpected totals: %+v", got)
	}
	if got.SubagentSessions != 1 || !got.Models["zai/glm-5.3"] || got.CostUSD != 0.01 {
		t.Fatalf("unexpected extras: %+v", got)
	}
}

func TestCollectOpenCodeBadSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.db")
	db, _ := sql.Open("sqlite", path)
	db.Exec("CREATE TABLE x (id text)")
	db.Close()
	if _, err := CollectOpenCode(path, "/w", []Window{{Start: base, End: base.Add(time.Minute)}}); err == nil {
		t.Fatal("expected schema error")
	}
}

// writeOpenCodeV2Fixture는 opencode 2.x 형식(session_v2·session_message, type 열·model 객체)이다.
// withV1이면 이전 전 1.x 테이블도 함께 남긴다(2.x 우선 — 이중 집계 방지 확인용).
func writeOpenCodeV2Fixture(t *testing.T, path, cwd string, withV1 bool) {
	t.Helper()
	if withV1 {
		writeOpenCodeFixture(t, path, cwd)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		"CREATE TABLE session_v2 (id text PRIMARY KEY, project_id text NOT NULL, parent_id text, directory text NOT NULL, time_created integer NOT NULL, time_updated integer NOT NULL)",
		"CREATE TABLE session_message (id text PRIMARY KEY, session_id text NOT NULL, type text NOT NULL, seq integer NOT NULL, time_created integer NOT NULL, time_updated integer NOT NULL, data text NOT NULL)",
		fmt.Sprintf("INSERT INTO session_v2 VALUES ('ses_main', 'prj', NULL, %q, 0, 0), ('ses_sub', 'prj', 'ses_main', %q, 0, 0), ('ses_other', 'prj', NULL, '/other', 0, 0)", cwd, cwd),
	}
	ms := base.UnixMilli()
	usage := func(in, out, reason, cr, cw int64, cost float64) string {
		return fmt.Sprintf(`"cost":%g,"tokens":{"input":%d,"output":%d,"reasoning":%d,"cache":{"read":%d,"write":%d}}`, cost, in, out, reason, cr, cw)
	}
	asst := func(in, out, reason, cr, cw int64, cost float64) string {
		return `{"agent":"build","model":{"id":"glm-5.3","providerID":"zai"},"content":[],` + usage(in, out, reason, cr, cw, cost) + `}`
	}
	rows := []struct {
		id, sess, typ string
		at            int64
		data          string
	}{
		{"u1", "ses_main", "user", ms + 1000, `{"text":"hi"}`},
		{"a1", "ses_main", "assistant", ms + 2000, asst(100, 10, 5, 1000, 50, 0.01)},
		{"a2", "ses_sub", "assistant", ms + 3000, asst(20, 2, 0, 200, 0, 0)},
		{"a3", "ses_main", "assistant", ms + 4000, `{"agent":"build","model":{"id":"glm-5.3","providerID":"zai"},"content":[]}`}, // 토큰 없음
		{"c1", "ses_main", "compaction", ms + 5000, `{"status":"completed","reason":"auto","summary":"s","model":{"id":"glm-5.3","providerID":"zai"},` + usage(7, 3, 0, 0, 0, 0) + `}`},
		{"a4", "ses_other", "assistant", ms + 2000, asst(9, 9, 9, 9, 9, 9)},
		{"a5", "ses_main", "assistant", ms + 3_600_000, asst(9, 9, 9, 9, 9, 9)},
	}
	for i, r := range rows {
		stmts = append(stmts, fmt.Sprintf("INSERT INTO session_message VALUES (%q, %q, %q, %d, %d, %d, '%s')", r.id, r.sess, r.typ, i, r.at, r.at, r.data))
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func TestCollectOpenCodeV2(t *testing.T) {
	for _, withV1 := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "opencode.db")
		cwd := "/work/proj"
		writeOpenCodeV2Fixture(t, path, cwd, withV1)
		got, err := CollectOpenCode(path, cwd, []Window{{Start: base, End: base.Add(time.Minute)}})
		if err != nil {
			t.Fatalf("withV1=%v: %v", withV1, err)
		}
		if got.Input != 127 || got.Output != 15 || got.Reasoning != 5 || got.CacheRead != 1200 || got.CacheWrite != 50 || got.Calls != 3 {
			t.Fatalf("withV1=%v: unexpected totals: %+v", withV1, got)
		}
		if got.SubagentSessions != 1 || len(got.Models) != 1 || !got.Models["zai/glm-5.3"] || got.CostUSD != 0.01 {
			t.Fatalf("withV1=%v: unexpected extras: %+v", withV1, got)
		}
	}
}

func TestDefaultOpenCodeDBEnv(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/data")
	t.Setenv("OPENCODE_DB", "")
	if got := DefaultOpenCodeDB(); got != filepath.Join("/data", "opencode", "opencode.db") {
		t.Fatalf("default: %s", got)
	}
	t.Setenv("OPENCODE_DB", "opencode-local.db")
	if got := DefaultOpenCodeDB(); got != filepath.Join("/data", "opencode", "opencode-local.db") {
		t.Fatalf("relative: %s", got)
	}
	t.Setenv("OPENCODE_DB", "/abs/x.db")
	if got := DefaultOpenCodeDB(); got != "/abs/x.db" {
		t.Fatalf("absolute: %s", got)
	}
}

func TestCollectReport(t *testing.T) {
	root := t.TempDir()
	cwd := "/work/proj"
	writeClaudeFixture(t, root, cwd)
	dbPath := filepath.Join(t.TempDir(), "opencode.db")
	writeOpenCodeFixture(t, dbPath, cwd)
	src := Sources{ClaudeProjectDirs: []string{root}, OpenCodeDB: dbPath, Cwd: cwd}
	execs := []Execution{
		{Role: "architect", Cmd: "claude", Start: base, End: base.Add(10 * time.Second)},
		{Role: "builder", Cmd: "/usr/local/bin/opencode", Start: base.Add(10 * time.Second), End: base.Add(time.Minute)},
		{Role: "verifier", Cmd: "agy", Start: base.Add(time.Minute), End: base.Add(2 * time.Minute)},
		{Role: "builder", Cmd: "opencode", Start: base.Add(2 * time.Minute)}, // 종료 시각 없음
	}
	r := Collect(src, execs)
	a, b, v := r.Roles["architect"], r.Roles["builder"], r.Roles["verifier"]
	if a.CLI != "claude" || a.Calls != 3 || a.TotalTokens != 16+152+1003+2004 {
		t.Fatalf("architect: %+v", a)
	}
	// 첫 Builder 구간은 10초부터 — a1(2초)은 제외, a2(3초)도 제외 → 0건
	if b.CLI != "opencode" || b.Executions != 2 || b.Measured != 1 || b.Calls != 0 {
		t.Fatalf("builder: %+v", b)
	}
	if v.CLI != "agy" || v.Measured != 0 {
		t.Fatalf("verifier: %+v", v)
	}
	notes := strings.Join(r.Notes, "\n")
	for _, want := range []string{"verifier: agy 사용량 수집 미지원", "builder: 종료 시각이 없는 실행은 제외", "builder: opencode 기록에서 해당 시간대 응답을 찾지 못함"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes missing %q:\n%s", want, notes)
		}
	}
	if s := r.Summary(); s != "architect(claude) 3.2k · builder(opencode) 0 · verifier(agy) -" {
		t.Errorf("summary: %q", s)
	}
}

func TestCollectEmptyAndKinds(t *testing.T) {
	if Collect(Sources{}, nil) != nil {
		t.Fatal("expected nil report")
	}
	for cmd, want := range map[string]string{"claude": "claude", "/opt/bin/opencode": "opencode", "OpenCode.exe": "opencode", "agy": "", "": ""} {
		if got := CLIKind(cmd); got != want {
			t.Errorf("CLIKind(%q)=%q want %q", cmd, got, want)
		}
	}
	if HumanTokens(6_600_000) != "6.6M" || HumanTokens(1000) != "1k" || HumanTokens(999) != "999" {
		t.Error("HumanTokens")
	}
}
