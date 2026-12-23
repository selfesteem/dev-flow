// Package usage aggregates per-role token usage from the records that agent
// CLIs leave on the local machine.
//
// dev-flow receives agent output as plain text, so it cannot see token counts
// directly. Instead it filters each CLI's own local records by execution time
// window (StartedAt~EndedAt) and working directory, then sums them.
//   - claude: ~/.claude/projects/{cwd mapping}/*.jsonl (claude --print writes
//     them by default too)
//   - opencode: ~/.local/share/opencode/opencode.db (1.x message·2.x
//     session_message tables)
//
// Other CLIs (agy and so on) are not collected and are noted in notes.
// Collection failures never block the pipeline (the same principle as the
// knowledge side feature) — callers merely append the Report to the result
// file.
package usage

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Method는 결과 파일에 남기는 집계 방식 설명이다.
const Method = "local_cli_records_by_time_window"

// Window는 실행 한 번의 시간 구간이다.
type Window struct {
	Start time.Time
	End   time.Time
}

func (w Window) contains(t time.Time) bool {
	return !t.Before(w.Start) && !t.After(w.End)
}

// Tokens는 한 CLI에서 모은 합계다.
type Tokens struct {
	Input      int64
	Output     int64
	CacheRead  int64
	CacheWrite int64
	Reasoning  int64
	CostUSD    float64
	// Calls는 집계한 모델 응답(API 호출) 수다.
	Calls int
	// SubagentSessions는 구간 안에서 활동한 하위(서브에이전트) 세션 수다.
	SubagentSessions int
	Models           map[string]bool
}

func (t *Tokens) addModel(m string) {
	if m == "" {
		return
	}
	if t.Models == nil {
		t.Models = map[string]bool{}
	}
	t.Models[m] = true
}

// Execution은 집계 대상 실행 한 건이다.
type Execution struct {
	Role  string // architect / planner / builder / verifier
	Cmd   string
	Start time.Time
	End   time.Time
}

// RoleUsage는 결과 파일에 기록하는 역할별 사용량이다.
type RoleUsage struct {
	CLI        string `json:"cli"`
	Executions int    `json:"executions"`
	// Measured는 사용량을 실제로 읽은 실행 수다(종료 시각이 없거나 미지원 CLI면 제외).
	Measured         int      `json:"measured_executions"`
	InputTokens      int64    `json:"input_tokens"`
	OutputTokens     int64    `json:"output_tokens"`
	CacheReadTokens  int64    `json:"cache_read_tokens"`
	CacheWriteTokens int64    `json:"cache_write_tokens"`
	ReasoningTokens  int64    `json:"reasoning_tokens,omitempty"`
	TotalTokens      int64    `json:"total_tokens"`
	CostUSD          float64  `json:"cost_usd,omitempty"`
	Calls            int      `json:"api_calls"`
	SubagentSessions int      `json:"subagent_sessions,omitempty"`
	Models           []string `json:"models,omitempty"`
}

// Report는 _RESULT.json의 usage 필드다.
type Report struct {
	Method string                `json:"method"`
	Roles  map[string]*RoleUsage `json:"roles"`
	Notes  []string              `json:"notes,omitempty"`
}

// Sources는 CLI별 로컬 기록 위치다. 테스트에서 임시 경로를 주입한다.
type Sources struct {
	ClaudeProjectDirs []string // .../projects 디렉터리 목록
	OpenCodeDB        string
	Cwd               string
}

// CLIKind는 명령에서 수집기 종류를 고른다(claude/opencode, 그 밖은 빈 문자열).
func CLIKind(cmd string) string {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(cmd)))
	base = strings.TrimSuffix(base, ".exe")
	switch base {
	case "claude":
		return "claude"
	case "opencode":
		return "opencode"
	}
	return ""
}

// Collect는 실행 목록을 역할·CLI별로 묶어 사용량을 모은다. 실행이 없으면 nil.
func Collect(src Sources, execs []Execution) *Report {
	if len(execs) == 0 {
		return nil
	}
	r := &Report{Method: Method, Roles: map[string]*RoleUsage{}}
	type key struct{ role, kind string }
	windows := map[key][]Window{}
	var order []key
	noted := map[string]bool{}
	note := func(s string) {
		if !noted[s] {
			noted[s] = true
			r.Notes = append(r.Notes, s)
		}
	}

	for _, ex := range execs {
		kind := CLIKind(ex.Cmd)
		ru := r.Roles[ex.Role]
		if ru == nil {
			ru = &RoleUsage{CLI: cliLabel(ex.Cmd)}
			r.Roles[ex.Role] = ru
		} else if l := cliLabel(ex.Cmd); !strings.Contains(ru.CLI, l) {
			ru.CLI += "+" + l // 대체(fallbacks) 전환으로 CLI가 섞인 경우
		}
		ru.Executions++
		if kind == "" {
			note(ex.Role + ": " + cliLabel(ex.Cmd) + " 사용량 수집 미지원")
			continue
		}
		if ex.Start.IsZero() || ex.End.IsZero() {
			note(ex.Role + ": 종료 시각이 없는 실행은 제외")
			continue
		}
		ru.Measured++
		k := key{ex.Role, kind}
		if _, ok := windows[k]; !ok {
			order = append(order, k)
		}
		windows[k] = append(windows[k], Window{Start: ex.Start, End: ex.End})
	}

	for _, k := range order {
		var t Tokens
		var err error
		switch k.kind {
		case "claude":
			t, err = CollectClaude(src.ClaudeProjectDirs, src.Cwd, windows[k])
		case "opencode":
			t, err = CollectOpenCode(src.OpenCodeDB, src.Cwd, windows[k])
		}
		if err != nil {
			note(k.role + ": " + k.kind + " 기록 읽기 실패 — " + err.Error())
		}
		ru := r.Roles[k.role]
		ru.InputTokens += t.Input
		ru.OutputTokens += t.Output
		ru.CacheReadTokens += t.CacheRead
		ru.CacheWriteTokens += t.CacheWrite
		ru.ReasoningTokens += t.Reasoning
		ru.CostUSD += t.CostUSD
		ru.Calls += t.Calls
		ru.SubagentSessions += t.SubagentSessions
		for m := range t.Models {
			ru.Models = append(ru.Models, m)
		}
		sort.Strings(ru.Models)
		if err == nil && t.Calls == 0 {
			note(k.role + ": " + k.kind + " 기록에서 해당 시간대 응답을 찾지 못함")
		}
	}
	for _, ru := range r.Roles {
		ru.TotalTokens = ru.InputTokens + ru.OutputTokens + ru.CacheReadTokens + ru.CacheWriteTokens + ru.ReasoningTokens
	}
	return r
}

func cliLabel(cmd string) string {
	if k := CLIKind(cmd); k != "" {
		return k
	}
	b := filepath.Base(strings.TrimSpace(cmd))
	if b == "" || b == "." {
		return "unknown"
	}
	return b
}

// Summary는 TUI 로그 한 줄용 요약이다. 예: "architect(claude) 12.3k · builder(opencode) 6.6M".
func (r *Report) Summary() string {
	if r == nil || len(r.Roles) == 0 {
		return ""
	}
	var parts []string
	for _, role := range []string{"architect", "planner", "builder", "verifier"} {
		ru := r.Roles[role]
		if ru == nil {
			continue
		}
		v := "-"
		if ru.Measured > 0 {
			v = HumanTokens(ru.TotalTokens)
		}
		parts = append(parts, role+"("+ru.CLI+") "+v)
	}
	return strings.Join(parts, " · ")
}

// HumanTokens는 토큰 수를 짧게 표시한다(1234→1.2k, 6600000→6.6M).
func HumanTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return trimZero(float64(n)/1_000_000) + "M"
	case n >= 1_000:
		return trimZero(float64(n)/1_000) + "k"
	}
	return strconv.FormatInt(n, 10)
}

func trimZero(f float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(f, 'f', 1, 64), ".0")
}
