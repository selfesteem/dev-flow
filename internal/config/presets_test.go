package config

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// 역할별 CLI 프리셋(설계 21 결정 사항)과 로컬 에이전트 저장(SetLocalAgent) 테스트.

// 프리셋 표의 claude·opencode 기본 조합은 DefaultConfig 값과 바이트 단위로 같아야 한다.
func TestAgentPreset_DefaultsMatch(t *testing.T) {
	cases := []struct{ role, name string }{
		{"architect", "claude"},
		{"verifier", "claude"},
		{"planner", "claude"},
		{"builder", "opencode"},
	}
	for _, c := range cases {
		got, ok := AgentPreset(c.role, c.name)
		if !ok {
			t.Fatalf("AgentPreset(%q, %q) ok=false, want true", c.role, c.name)
		}
		want := DefaultConfig().Agents[c.role]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("AgentPreset(%q, %q) = %+v, want DefaultConfig().Agents[%q] %+v", c.role, c.name, got, c.role, want)
		}
	}
}

// 설계 21의 표 값 전수 고정(역할 4 × CLI 3).
func TestAgentPreset_Table(t *testing.T) {
	tests := []struct {
		role, name string
		want       AgentConfig
	}{
		{"architect", "claude", AgentConfig{
			Name: "Claude Code", Cmd: "claude",
			Args:        []string{"--print", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"},
			PromptInput: PromptInputStdin,
		}},
		{"architect", "opencode", AgentConfig{
			Name: "OpenCode", Cmd: "opencode",
			Args: []string{"run", "--auto", "\"{prompt}\"", "|", "tee", "{filename}"},
		}},
		{"architect", "agy", AgentConfig{
			Name: "Antigravity CLI", Cmd: "agy",
			Args: []string{"-p", "\"{prompt}\"", "--dangerously-skip-permissions", "|", "tee", "{filename}"},
		}},
		{"planner", "claude", AgentConfig{
			Name: "Claude Code", Cmd: "claude",
			Args:        []string{"--print", "--model", "opus", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"},
			PromptInput: PromptInputStdin,
		}},
		{"planner", "opencode", AgentConfig{
			Name: "OpenCode", Cmd: "opencode",
			Args: []string{"run", "--auto", "\"{prompt}\"", "|", "tee", "{filename}"},
		}},
		{"planner", "agy", AgentConfig{
			Name: "Antigravity CLI", Cmd: "agy",
			Args: []string{"-p", "\"{prompt}\"", "--dangerously-skip-permissions", "|", "tee", "{filename}"},
		}},
		{"builder", "claude", AgentConfig{
			Name: "Claude Code", Cmd: "claude",
			Args:        []string{"--print", "--dangerously-skip-permissions", "\"{prompt}\""},
			PromptInput: PromptInputStdin,
		}},
		{"builder", "opencode", AgentConfig{
			Name: "OpenCode", Cmd: "opencode",
			Args:   []string{"run", "--agent", "build", "--auto", "\"{prompt}\"", "-f", "{filename}"},
			UsePty: true,
		}},
		{"builder", "agy", AgentConfig{
			Name: "Antigravity CLI", Cmd: "agy",
			Args: []string{"-p", "\"{prompt}\"", "--dangerously-skip-permissions"},
		}},
		{"verifier", "claude", AgentConfig{
			Name: "Claude Code", Cmd: "claude",
			Args:        []string{"--print", "--dangerously-skip-permissions", "{prompt}"},
			PromptInput: PromptInputStdin,
		}},
		{"verifier", "opencode", AgentConfig{
			Name: "OpenCode", Cmd: "opencode",
			Args: []string{"run", "--auto", "\"{prompt}\""},
		}},
		{"verifier", "agy", AgentConfig{
			Name: "Antigravity CLI", Cmd: "agy",
			Args: []string{"-p", "{prompt}", "--dangerously-skip-permissions"},
		}},
	}
	for _, tc := range tests {
		got, ok := AgentPreset(tc.role, tc.name)
		if !ok {
			t.Errorf("AgentPreset(%q, %q) ok=false, want true", tc.role, tc.name)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("AgentPreset(%q, %q) = %+v, want %+v", tc.role, tc.name, got, tc.want)
		}
	}

	// 알 수 없는 이름 → ok=false.
	if _, ok := AgentPreset("verifier", "unknown"); ok {
		t.Error("AgentPreset(unknown) ok=true, want false")
	}
}

// MatchAgentPreset: 일치 이름 반환, Name 무시, 필드 하나라도 다르면 "".
func TestMatchAgentPreset(t *testing.T) {
	if got := MatchAgentPreset("builder", DefaultConfig().Agents["builder"]); got != "opencode" {
		t.Errorf("MatchAgentPreset(기본 builder) = %q, want %q", got, "opencode")
	}

	// agy verifier 프리셋과 Args만 같고 UsePty=true → "".
	agy, _ := AgentPreset("verifier", "agy")
	agy.UsePty = true
	if got := MatchAgentPreset("verifier", agy); got != "" {
		t.Errorf("MatchAgentPreset(UsePty만 다른 agy verifier) = %q, want %q", got, "")
	}

	// Name은 비교에서 제외 — 프리셋에서 Name만 바꾸면 여전히 일치.
	named, _ := AgentPreset("verifier", "agy")
	named.Name = "사용자 이름"
	if got := MatchAgentPreset("verifier", named); got != "agy" {
		t.Errorf("MatchAgentPreset(Name만 다른 agy verifier) = %q, want %q", got, "agy")
	}

	// 사용자 정의 Cmd → "".
	if got := MatchAgentPreset("verifier", AgentConfig{Cmd: "x"}); got != "" {
		t.Errorf("MatchAgentPreset(사용자 정의) = %q, want %q", got, "")
	}
}

// 파일이 없으면 .dev-flow/ 디렉터리를 만들고 {"agents":{…}}만 기록한다.
func TestSetLocalAgent_CreatesFile(t *testing.T) {
	t.Chdir(t.TempDir())

	agy, ok := AgentPreset("verifier", "agy")
	if !ok {
		t.Fatal("verifier/agy 프리셋 없음")
	}
	if err := SetLocalAgent("verifier", agy); err != nil {
		t.Fatalf("SetLocalAgent: %v", err)
	}

	data, err := os.ReadFile(LocalConfigFile)
	if err != nil {
		t.Fatalf("로컬 설정 파일 미생성: %v", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("생성된 파일이 JSON이 아님: %v\n%s", err, data)
	}
	if len(root) != 1 {
		t.Errorf("최상위 키 = %d개(%v), want 1(agents만)", len(root), keysOf(root))
	}
	var agents map[string]json.RawMessage
	if err := json.Unmarshal(root["agents"], &agents); err != nil {
		t.Fatalf("agents 파싱 실패: %v", err)
	}
	var got AgentConfig
	if err := json.Unmarshal(agents["verifier"], &got); err != nil {
		t.Fatalf("agents.verifier 파싱 실패: %v", err)
	}
	if got.Cmd != "agy" {
		t.Errorf("agents.verifier.cmd = %q, want %q", got.Cmd, "agy")
	}
	want := agy
	want.PromptInput = PromptInputArg // 저장 시 항상 명시(전역 상속 방지)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("agents.verifier = %+v, want %+v", got, want)
	}
}

// 다른 키(maxRetries·foo·agents.builder)는 보존하고 agents.verifier만 추가한다.
func TestSetLocalAgent_PreservesOtherKeys(t *testing.T) {
	t.Chdir(t.TempDir())
	original := `{"maxRetries":5,"foo":{"x":1},"agents":{"builder":{"cmd":"b"}}}`
	writeFileT(t, LocalConfigFile, original)

	agy, _ := AgentPreset("verifier", "agy")
	if err := SetLocalAgent("verifier", agy); err != nil {
		t.Fatalf("SetLocalAgent: %v", err)
	}

	data, err := os.ReadFile(LocalConfigFile)
	if err != nil {
		t.Fatalf("로컬 설정 파일 읽기 실패: %v", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("파싱 실패: %v\n%s", err, data)
	}
	if string(root["maxRetries"]) != "5" {
		t.Errorf("maxRetries = %s, want 5", root["maxRetries"])
	}
	var foo map[string]int
	if err := json.Unmarshal(root["foo"], &foo); err != nil || foo["x"] != 1 {
		t.Errorf("foo 보존 실패: %s (%v)", root["foo"], err)
	}
	var agents map[string]json.RawMessage
	if err := json.Unmarshal(root["agents"], &agents); err != nil {
		t.Fatalf("agents 파싱 실패: %v", err)
	}
	var builder AgentConfig
	if err := json.Unmarshal(agents["builder"], &builder); err != nil || builder.Cmd != "b" {
		t.Errorf("agents.builder 보존 실패: %s (%v)", agents["builder"], err)
	}
	if _, ok := agents["verifier"]; !ok {
		t.Errorf("agents.verifier 미추가: %v", keysOf(agents))
	}
}

// 깨진 JSON이면 오류를 반환하고 파일을 덮어쓰지 않는다.
func TestSetLocalAgent_InvalidJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	original := "{"
	writeFileT(t, LocalConfigFile, original)

	agy, _ := AgentPreset("verifier", "agy")
	if err := SetLocalAgent("verifier", agy); err == nil {
		t.Fatal("깨진 JSON에서 SetLocalAgent 성공, want 오류")
	}

	data, err := os.ReadFile(LocalConfigFile)
	if err != nil {
		t.Fatalf("파일 읽기 실패: %v", err)
	}
	if string(data) != original {
		t.Errorf("파일 내용 변경됨: %q, want %q", data, original)
	}
}

// AgentRoles 밖의 역할(curator)은 오류.
func TestSetLocalAgent_UnknownRole(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := SetLocalAgent("curator", AgentConfig{Cmd: "claude"}); err == nil {
		t.Fatal("알 수 없는 역할(curator)에서 SetLocalAgent 성공, want 오류")
	}
}

// "agents": null(유효 JSON)은 nil 맵 패닉 없이 role 추가만 해야 한다.
func TestSetLocalAgent_NullAgents(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFileT(t, LocalConfigFile, `{"maxRetries":3,"agents":null}`)

	agy, _ := AgentPreset("verifier", "agy")
	if err := SetLocalAgent("verifier", agy); err != nil {
		t.Fatalf("SetLocalAgent: %v", err)
	}

	data, err := os.ReadFile(LocalConfigFile)
	if err != nil {
		t.Fatalf("파일 읽기 실패: %v", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("파싱 실패: %v\n%s", err, data)
	}
	if string(root["maxRetries"]) != "3" {
		t.Errorf("maxRetries = %s, want 3", root["maxRetries"])
	}
	var agents map[string]json.RawMessage
	if err := json.Unmarshal(root["agents"], &agents); err != nil {
		t.Fatalf("agents 파싱 실패: %v", err)
	}
	var got AgentConfig
	if err := json.Unmarshal(agents["verifier"], &got); err != nil {
		t.Fatalf("agents.verifier 파싱 실패: %v", err)
	}
	if got.Cmd != "agy" {
		t.Errorf("agents.verifier.cmd = %q, want agy", got.Cmd)
	}
}

// 파일 전체가 null(유효 JSON)이어도 패닉 없이 agents만 새로 쓴다.
func TestSetLocalAgent_NullRoot(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFileT(t, LocalConfigFile, `null`)

	agy, _ := AgentPreset("verifier", "agy")
	if err := SetLocalAgent("verifier", agy); err != nil {
		t.Fatalf("SetLocalAgent: %v", err)
	}

	data, err := os.ReadFile(LocalConfigFile)
	if err != nil {
		t.Fatalf("파일 읽기 실패: %v", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("파싱 실패: %v\n%s", err, data)
	}
	if len(root) != 1 || root["agents"] == nil {
		t.Errorf("최상위 키 = %v, want agents 하나", keysOf(root))
	}
}

func keysOf(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// 전역 설정이 promptInput을 명시해도, 로컬에 저장한 arg 계열 프리셋(opencode·agy)은
// 재로드 후 그 프리셋 그대로여야 한다 — omitempty로 키가 빠져 전역 stdin을 상속하던 회귀 방지.
func TestSetLocalAgent_PromptInputNotInheritedFromGlobal(t *testing.T) {
	global := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", global)
	t.Setenv("DEV_FLOW_CONFIG_HOME", "")
	if err := os.MkdirAll(GlobalConfigDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	globalJSON := `{"agents":{"verifier":{"cmd":"claude","args":["--print","{prompt}"],"promptInput":"stdin"},` +
		`"builder":{"cmd":"opencode","args":["run","{prompt}"],"promptInput":"stdin"}}}`
	if err := os.WriteFile(GlobalConfigPath(), []byte(globalJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())

	for _, c := range []struct{ role, name string }{{"verifier", "agy"}, {"builder", "opencode"}} {
		p, _ := AgentPreset(c.role, c.name)
		if err := SetLocalAgent(c.role, p); err != nil {
			t.Fatalf("SetLocalAgent(%s): %v", c.role, err)
		}
	}
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	for _, c := range []struct{ role, name string }{{"verifier", "agy"}, {"builder", "opencode"}} {
		got := cfg.Agents[c.role]
		if got.PromptInput == PromptInputStdin {
			t.Errorf("%s promptInput = stdin (전역에서 상속됨)", c.role)
		}
		if m := MatchAgentPreset(c.role, got); m != c.name {
			t.Errorf("MatchAgentPreset(%s) = %q, want %q (%+v)", c.role, m, c.name, got)
		}
	}
}

// promptInput ""와 "arg"는 같은 전달 방식이므로 프리셋 비교에서 같게 본다.
func TestMatchAgentPreset_ArgEqualsEmpty(t *testing.T) {
	p, _ := AgentPreset("verifier", "agy")
	p.PromptInput = PromptInputArg
	if got := MatchAgentPreset("verifier", p); got != "agy" {
		t.Errorf("MatchAgentPreset = %q, want agy", got)
	}
}

// 반환된 Args를 고쳐도 내장 표와 DefaultConfig가 오염되지 않아야 한다.
func TestAgentPreset_ArgsNotShared(t *testing.T) {
	p, _ := AgentPreset("verifier", "claude")
	p.Args[0] = "MUTATED"
	again, _ := AgentPreset("verifier", "claude")
	if again.Args[0] == "MUTATED" || DefaultConfig().Agents["verifier"].Args[0] == "MUTATED" {
		t.Error("프리셋 Args가 공유되어 오염됨")
	}
}

// /agents로 CLI를 바꿔도 로컬 파일에 있던 fallbacks는 그대로 남는다(설계 23 §7).
func TestSetLocalAgentPreservesLocalFallbacks(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFileT(t, LocalConfigFile, `{"agents": {"verifier": {"cmd": "claude", "args": ["--print"], "fallbacks": [{"name": "OpenCode GPT", "cmd": "opencode", "args": ["run", "{prompt}"]}]}}}`)
	agy, _ := AgentPreset("verifier", "agy")
	if err := SetLocalAgent("verifier", agy); err != nil {
		t.Fatal(err)
	}
	got := readLocalVerifierT(t)
	if got.Cmd != "agy" {
		t.Errorf("cmd = %q, want agy", got.Cmd)
	}
	if len(got.Fallbacks) != 1 || got.Fallbacks[0].Cmd != "opencode" {
		t.Errorf("fallbacks = %+v, want 기존 1개 보존", got.Fallbacks)
	}
}

// 로컬에 fallbacks가 없으면 키를 쓰지 않아 전역 fallbacks 상속이 유지된다.
func TestSetLocalAgentKeepsInheritedFallbacks(t *testing.T) {
	t.Chdir(t.TempDir())
	agy, _ := AgentPreset("verifier", "agy")
	agy.Fallbacks = []AgentConfig{{Cmd: "opencode"}} // 메모리 병합값이 섞여 들어와도 쓰지 않는다
	if err := SetLocalAgent("verifier", agy); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(LocalConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "fallbacks") {
		t.Errorf("로컬에 없던 fallbacks가 저장됨: %s", data)
	}
}

func readLocalVerifierT(t *testing.T) AgentConfig {
	t.Helper()
	data, err := os.ReadFile(LocalConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	var root struct {
		Agents map[string]AgentConfig `json:"agents"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("JSON 파싱: %v\n%s", err, data)
	}
	return root.Agents["verifier"]
}

// 리뷰 #2: 로컬의 "fallbacks": [](대체 끔)도 그대로 보존한다 — 지워지면 전역 대체가 되살아난다.
func TestSetLocalAgentPreservesDisabledFallbacks(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFileT(t, LocalConfigFile, `{"agents": {"verifier": {"cmd": "claude", "args": ["--print"], "fallbacks": []}}}`)
	agy, _ := AgentPreset("verifier", "agy")
	if err := SetLocalAgent("verifier", agy); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(LocalConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	var root struct {
		Agents map[string]map[string]json.RawMessage `json:"agents"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	if raw, ok := root.Agents["verifier"]["fallbacks"]; !ok || string(raw) != "[]" {
		t.Errorf("fallbacks = %q (있음=%v), want [] 보존\n%s", raw, ok, data)
	}
}
