package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/version"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// chdirTemp는 임시 디렉터리로 cwd를 이동하고 테스트 종료 시 복구한다.
// 글로벌 설정 경로(XDG_CONFIG_HOME)도 임시 디렉터리로 격리한다.
// 프로세스 전역 상태(cwd, 환경변수)를 변경하므로 t.Parallel 금지.
func chdirTemp(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldWd); err != nil {
			t.Errorf("restore cwd to %s: %v", oldWd, err)
		}
	})

	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg-config"))

	return dir
}

func writeFileT(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func writeGlobalConfig(t *testing.T, content string) {
	t.Helper()

	globalDir := GlobalConfigDir()
	if err := os.MkdirAll(globalDir, 0755); err != nil {
		t.Fatalf("mkdir %s: %v", globalDir, err)
	}
	writeFileT(t, GlobalConfigPath(), content)
}

// 기본값만 존재: 글로벌/로컬 파일이 없으면 DefaultConfig와 동일해야 한다.
func TestLoadConfigDefaultsOnly(t *testing.T) {
	chdirTemp(t)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	if want := DefaultConfig(); !reflect.DeepEqual(got, want) {
		t.Errorf("LoadConfig() = %+v, want %+v", got, want)
	}
}

// 글로벌만 존재: 부분 필드만 있을 때 나머지는 기본값 보존.
func TestLoadConfigGlobalPartial(t *testing.T) {
	chdirTemp(t)
	writeGlobalConfig(t, `{"maxRetries": 5, "gitAutoCommit": false}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	if got.MaxRetries != 5 {
		t.Errorf("MaxRetries = %d, want 5 (global)", got.MaxRetries)
	}
	if got.GitAutoCommit {
		t.Errorf("GitAutoCommit = true, want false (global)")
	}
	if got.GitAutoPush {
		t.Errorf("GitAutoPush = true, want false (default, global에서 미설정)")
	}
	if got.IncludeGitContext {
		t.Errorf("IncludeGitContext = true, want false (default, global에서 미설정)")
	}
	if _, ok := got.Agents["architect"]; !ok {
		t.Errorf("Agents[architect] 누락 — 기본 에이전트 정의가 보존되어야 함")
	}
}

// 로컬만 존재: 부분 필드만 있을 때 나머지는 기본값 보존.
func TestLoadConfigLocalPartial(t *testing.T) {
	chdirTemp(t)
	writeFileT(t, LocalConfigFile, `{"gitAutoPush": true}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	if !got.GitAutoPush {
		t.Errorf("GitAutoPush = false, want true (local)")
	}
	if got.MaxRetries != 3 {
		t.Errorf("MaxRetries = %d, want 3 (default)", got.MaxRetries)
	}
	if !got.GitAutoCommit {
		t.Errorf("GitAutoCommit = false, want true (default)")
	}
}

// 27번 설계 A2: 재시도 피드백 상한(최상위 maxFeedbackBytes).
// 기본 8000, 0=무제한(값 보존), 음수=8000 보정+경고.
func TestLoadConfigMaxFeedbackBytes(t *testing.T) {
	t.Run("기본값 8000", func(t *testing.T) {
		chdirTemp(t)
		got, err := LoadConfig()
		if err != nil {
			t.Fatalf("LoadConfig() error = %v", err)
		}
		if got.MaxFeedbackBytes != 8000 {
			t.Errorf("MaxFeedbackBytes = %d, want 8000 (default)", got.MaxFeedbackBytes)
		}
	})

	t.Run("0은 무제한으로 보존", func(t *testing.T) {
		chdirTemp(t)
		writeFileT(t, LocalConfigFile, `{"maxFeedbackBytes": 0}`)
		got, err := LoadConfig()
		if err != nil {
			t.Fatalf("LoadConfig() error = %v", err)
		}
		if got.MaxFeedbackBytes != 0 {
			t.Errorf("MaxFeedbackBytes = %d, want 0 (무제한 보존)", got.MaxFeedbackBytes)
		}
	})

	t.Run("음수는 기본값 보정+경고", func(t *testing.T) {
		chdirTemp(t)
		writeFileT(t, LocalConfigFile, `{"maxFeedbackBytes": -5}`)
		got, err := LoadConfig()
		if err != nil {
			t.Fatalf("LoadConfig() error = %v", err)
		}
		if got.MaxFeedbackBytes != 8000 {
			t.Errorf("MaxFeedbackBytes = %d, want 8000 (음수 보정)", got.MaxFeedbackBytes)
		}
		found := false
		for _, w := range got.Warnings {
			if strings.Contains(w, "maxFeedbackBytes") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Warnings에 maxFeedbackBytes 언급 없음: %v", got.Warnings)
		}
	})

	t.Run("양수 값 보존", func(t *testing.T) {
		chdirTemp(t)
		writeFileT(t, LocalConfigFile, `{"maxFeedbackBytes": 5000}`)
		got, err := LoadConfig()
		if err != nil {
			t.Fatalf("LoadConfig() error = %v", err)
		}
		if got.MaxFeedbackBytes != 5000 {
			t.Errorf("MaxFeedbackBytes = %d, want 5000", got.MaxFeedbackBytes)
		}
	})
}

// 글로벌+로컬: 로컬이 우선, 양쪽 모두 미설정 필드는 글로벌/기본값 보존.
func TestLoadConfigLayeringPrecedence(t *testing.T) {
	chdirTemp(t)
	writeGlobalConfig(t, `{"maxRetries": 5, "gitAutoCommit": false}`)
	writeFileT(t, LocalConfigFile, `{"maxRetries": 1}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	if got.MaxRetries != 1 {
		t.Errorf("MaxRetries = %d, want 1 (local이 global보다 우선)", got.MaxRetries)
	}
	if got.GitAutoCommit {
		t.Errorf("GitAutoCommit = true, want false (global 값 보존, local에서 미설정)")
	}
}

// agents 부분 병합: builder의 usePty만 설정 시 name/cmd/args는 하위 계층 값 유지.
// P2-2 timeouts: 기본은 꺼짐, 계층별 필드 병합, 음수는 0(꺼짐)으로 정규화.
func TestLoadConfigTimeoutsMergeAndNormalize(t *testing.T) {
	chdirTemp(t)
	writeGlobalConfig(t, `{"timeouts": {"stallSeconds": 60, "stages": {"builder": 120, "verifier": 90}}}`)
	writeFileT(t, LocalConfigFile, `{"timeouts": {"stallSeconds": 30}}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got.Timeouts.StallSeconds != 30 {
		t.Errorf("StallSeconds = %d, want 30 (local 우선)", got.Timeouts.StallSeconds)
	}
	if got.Timeouts.Stages["builder"] != 120 || got.Timeouts.Stages["verifier"] != 90 {
		t.Errorf("Stages = %v, want global 값 보존", got.Timeouts.Stages)
	}
	if def := DefaultConfig().Timeouts; def.StallSeconds != 0 || len(def.Stages) != 0 {
		t.Errorf("기본 timeouts는 꺼져 있어야 함: %+v", def)
	}

	norm := NormalizeTimeouts(TimeoutsConfig{
		StallSeconds: -1,
		Stages:       map[string]int{"builder": -5, "verifier": 20},
	})
	if norm.StallSeconds != 0 || norm.Stages["builder"] != 0 || norm.Stages["verifier"] != 20 {
		t.Errorf("NormalizeTimeouts = %+v, want 음수 0 보정", norm)
	}
}

func TestLoadConfigAgentsPartialMerge(t *testing.T) {
	chdirTemp(t)
	writeFileT(t, LocalConfigFile, `{"agents": {"builder": {"usePty": false}}}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	builder, ok := got.Agents["builder"]
	if !ok {
		t.Fatalf("Agents[builder] 누락")
	}

	if builder.UsePty {
		t.Errorf("builder.UsePty = true, want false (local 설정)")
	}

	defBuilder := DefaultConfig().Agents["builder"]
	if builder.Name != defBuilder.Name {
		t.Errorf("builder.Name = %q, want %q (default 보존)", builder.Name, defBuilder.Name)
	}
	if builder.Cmd != defBuilder.Cmd {
		t.Errorf("builder.Cmd = %q, want %q (default 보존)", builder.Cmd, defBuilder.Cmd)
	}
	if !reflect.DeepEqual(builder.Args, defBuilder.Args) {
		t.Errorf("builder.Args = %v, want %v (default 보존)", builder.Args, defBuilder.Args)
	}

	// 미설정 에이전트는 기본값 그대로
	arch, ok := got.Agents["architect"]
	if !ok {
		t.Fatalf("Agents[architect] 누락 — 부분 병합이 다른 에이전트에 영향 주면 안 됨")
	}
	if !reflect.DeepEqual(arch, DefaultConfig().Agents["architect"]) {
		t.Errorf("Agents[architect] = %+v, want 기본값 그대로", arch)
	}
}

// agents 계층 병합: 글로벌이 args, 로컬이 name을 설정하면 둘 다 적용.
func TestLoadConfigAgentsLayeredFields(t *testing.T) {
	chdirTemp(t)
	writeGlobalConfig(t, `{"agents": {"verifier": {"args": ["--print", "{prompt}"]}}}`)
	writeFileT(t, LocalConfigFile, `{"agents": {"verifier": {"name": "LocalVerifier"}}}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	verifier := got.Agents["verifier"]
	if verifier.Name != "LocalVerifier" {
		t.Errorf("verifier.Name = %q, want %q (local 우선)", verifier.Name, "LocalVerifier")
	}
	if !reflect.DeepEqual(verifier.Args, []string{"--print", "{prompt}"}) {
		t.Errorf("verifier.Args = %v, want [--print {prompt}] (global 값 보존)", verifier.Args)
	}
}

// 형식 오류 파일: 파싱 실패 시 에러 메시지에 해당 경로 포함.
func TestLoadConfigInvalidGlobal(t *testing.T) {
	chdirTemp(t)
	writeGlobalConfig(t, `{invalid json`)

	_, err := LoadConfig()
	if err == nil {
		t.Fatalf("LoadConfig() 에러가 발생해야 함 (invalid global)")
	}
	if want := GlobalConfigPath(); !strings.Contains(err.Error(), want) {
		t.Errorf("에러 메시지에 글로벌 경로(%q) 미포함: %v", want, err)
	}
}

func TestLoadConfigInvalidLocal(t *testing.T) {
	chdirTemp(t)
	writeFileT(t, LocalConfigFile, `{invalid json`)

	_, err := LoadConfig()
	if err == nil {
		t.Fatalf("LoadConfig() 에러가 발생해야 함 (invalid local)")
	}
	if !strings.Contains(err.Error(), LocalConfigFile) {
		t.Errorf("에러 메시지에 로컬 경로 미포함: %v", err)
	}
}

// CheckGitRepo: .git 디렉터리 존재 여부 판정.
func TestCheckGitRepo(t *testing.T) {
	dir := chdirTemp(t)

	if CheckGitRepo() {
		t.Errorf("CheckGitRepo() = true, want false (.git 없음)")
	}

	if err := os.Mkdir(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if !CheckGitRepo() {
		t.Errorf("CheckGitRepo() = false, want true (.git 존재)")
	}
}

func TestLoadModeDefaultsToBuild(t *testing.T) {
	t.Chdir(t.TempDir())
	if got := LoadMode(); got != workflow.ModeBuild {
		t.Errorf("파일 없음: LoadMode() = %q, want build", got)
	}
	if err := os.MkdirAll(DataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ModeFile, []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LoadMode(); got != workflow.ModeBuild {
		t.Errorf("garbage: LoadMode() = %q, want build", got)
	}
}

func TestSaveLoadModeRoundTrip(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := SaveMode(workflow.ModePlan); err != nil {
		t.Fatalf("SaveMode: %v", err)
	}
	if got := LoadMode(); got != workflow.ModePlan {
		t.Errorf("LoadMode() = %q, want plan", got)
	}
	data, err := os.ReadFile(ModeFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "plan" {
		t.Errorf("파일 내용 = %q, want %q", data, "plan")
	}
}

// agy_verifier_config_test T1 — verifier를 agy(Antigravity CLI)로 바ꂨ 로컬
// 설정(.dev-flow/config.json 실제 내용과 동일)이 3단계 병합에서 어떻게
// 적용되는지 검증한다. 임시 CWD + 임시 XDG_CONFIG_HOME(chdirTemp)으로 실제
// 사용자 전역 설정(~/.config/dev-flow)을 읽지 않는다.
func TestLoadConfigAgyVerifierOverride(t *testing.T) {
	dir := chdirTemp(t)

	// 사용자가 수정한 .dev-flow/config.json 원문(2026-11-20 기준).
	writeFileT(t, LocalConfigFile, `{
  "maxRetries": 3,
  "gitAutoCommit": true,
  "gitAutoPush": false,
  "includeGitContext": false,
  "agents": {
    "architect": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"],
      "usePty": false
    },
    "builder": {
      "name": "OpenCode",
      "cmd": "opencode",
      "args": ["run", "--agent", "build", "--auto", "\"{prompt}\"", "-f", "{filename}"],
      "usePty": true
    },
    "verifier": {
      "name": "Antigravity CLI",
      "cmd": "agy",
      "args": ["-p", "{prompt}", "--dangerously-skip-permissions"],
      "usePty": false
    }
  }
}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	// 글로벌 설정 경로가 임시 디렉터리 안에 있어야 함(실전 ~/.config 미접근).
	if gp := GlobalConfigPath(); !strings.HasPrefix(gp, dir) {
		t.Errorf("GlobalConfigPath() = %q, want %s 하위(전역 설정 격리 실패)", gp, dir)
	}

	// verifier: 로컬 블록이 4필드 모두 설정됐으므로 키 단위 전체 교체.
	verifier, ok := got.Agents["verifier"]
	if !ok {
		t.Fatalf("Agents[verifier] 누락")
	}
	wantVerifier := AgentConfig{
		Name:   "Antigravity CLI",
		Cmd:    "agy",
		Args:   []string{"-p", "{prompt}", "--dangerously-skip-permissions"},
		UsePty: false,
	}
	if !reflect.DeepEqual(verifier, wantVerifier) {
		t.Errorf("verifier = %+v, want %+v (로컬 agy 블록 전체 적용)", verifier, wantVerifier)
	}

	// architect·builder: 로컬 값 그대로(파이프 포함 architect, PTY builder).
	wantArchitect := AgentConfig{
		Name:   "Claude Code",
		Cmd:    "claude",
		Args:   []string{"--print", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"},
		UsePty: false,
		// 로컬이 promptInput을 명시하지 않으면 기본값(claude 계열 stdin)을
		// 상속하지 않는다(P0-2 호환 규칙 — 기존 로컬 설정은 arg 동작 유지).
	}
	if gotArchitect := got.Agents["architect"]; !reflect.DeepEqual(gotArchitect, wantArchitect) {
		t.Errorf("architect = %+v, want %+v (로컬 값 유지)", gotArchitect, wantArchitect)
	}
	wantBuilder := AgentConfig{
		Name:   "OpenCode",
		Cmd:    "opencode",
		Args:   []string{"run", "--agent", "build", "--auto", "\"{prompt}\"", "-f", "{filename}"},
		UsePty: true,
	}
	if gotBuilder := got.Agents["builder"]; !reflect.DeepEqual(gotBuilder, wantBuilder) {
		t.Errorf("builder = %+v, want %+v (로컬 값 유지)", gotBuilder, wantBuilder)
	}

	// planner·curator: 로컬에 없으므로 DefaultConfig 값 유지.
	def := DefaultConfig()
	for _, key := range []string{"planner", "curator"} {
		if gotAgent, want := got.Agents[key], def.Agents[key]; !reflect.DeepEqual(gotAgent, want) {
			t.Errorf("Agents[%s] = %+v, want 기본값 %+v (로컬 미설정 → Default 유지)", key, gotAgent, want)
		}
	}
}

func TestDefaultConfigHasPlanner(t *testing.T) {
	got := DefaultConfig().Agents["planner"].Args
	want := []string{"--print", "--model", "opus", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("planner args = %v, want %v", got, want)
	}
}

// 공개 저장소 전환 후에도 기본 update 대상이 version.Repo와 일치해야 한다
// (모듈 경로·README와 함께 참조 일치를 지키는 회귀 방지).
func TestDefaultConfigUpdateRepoMatchesVersionRepo(t *testing.T) {
	if got := DefaultConfig().Update.Repo; got != version.Repo {
		t.Errorf("DefaultConfig().Update.Repo = %q, want version.Repo %q", got, version.Repo)
	}
}

// P0-2: promptInput은 필드 단위로 병합되고 JSON 왕복에서 보존된다.
func TestLoadConfigPromptInputMergeAndRoundTrip(t *testing.T) {
	chdirTemp(t)
	// 글로벌: builder를 stdin으로. 로컬: builder를 file로, verifier는 미설정.
	writeGlobalConfig(t, `{"agents": {"builder": {"promptInput": "stdin"}}}`)
	writeFileT(t, LocalConfigFile, `{"agents": {"builder": {"promptInput": "file"}}}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}

	if got.Agents["builder"].PromptInput != PromptInputFile {
		t.Errorf("builder.promptInput = %q, want file (local 우선)", got.Agents["builder"].PromptInput)
	}
	// verifier는 어느 계층에서도 미설정 → 기본값(claude 계열 stdin).
	if got.Agents["verifier"].PromptInput != PromptInputStdin {
		t.Errorf("verifier.promptInput = %q, want %q (기본값)", got.Agents["verifier"].PromptInput, PromptInputStdin)
	}

	// JSON 왕복: AgentConfig → 마셜 → 언마셜에서 값 보존.
	data, err := json.Marshal(got.Agents["builder"])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back AgentConfig
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.PromptInput != PromptInputFile {
		t.Errorf("JSON 왕복 후 promptInput = %q, want file", back.PromptInput)
	}
}

// language: 스칼라 병합 규칙 — 전역 en, 로컬 미지정이면 en 유지, 로컬 명시면 로컬 우선.
func TestLoadConfigLanguageMerge(t *testing.T) {
	chdirTemp(t)
	writeGlobalConfig(t, `{"language": "en"}`)
	writeFileT(t, LocalConfigFile, `{"maxRetries": 1}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got.Language != LanguageEn {
		t.Errorf("Language = %q, want %q (전역 en, 로컬 미지정)", got.Language, LanguageEn)
	}

	writeFileT(t, LocalConfigFile, `{"language": "ko"}`)
	got, err = LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got.Language != LanguageKo {
		t.Errorf("Language = %q, want %q (로컬 명시 우선)", got.Language, LanguageKo)
	}
}

// language 정규화: 알 수 없는 값은 auto로 바꾸고 경고를 남긴다. auto/공백은 경고 없음.
func TestLoadConfigLanguageNormalize(t *testing.T) {
	chdirTemp(t)
	writeFileT(t, LocalConfigFile, `{"language": "klingon"}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got.Language != LanguageAuto {
		t.Errorf("Language = %q, want %q (알 수 없는 값)", got.Language, LanguageAuto)
	}
	if warnings := strings.Join(got.Warnings, "\n"); !strings.Contains(warnings, "language") {
		t.Errorf("language 정규화 경고 없음: %v", got.Warnings)
	}

	// 대소문자·공백은 정리하고 경고하지 않는다.
	if lang, warns := NormalizeLanguage("  EN "); lang != LanguageEn || len(warns) != 0 {
		t.Errorf("NormalizeLanguage(%q) = %q, %v; want %q, no warnings", "  EN ", lang, warns, LanguageEn)
	}
	if lang, warns := NormalizeLanguage(""); lang != "" || len(warns) != 0 {
		t.Errorf("NormalizeLanguage(\"\") = %q, %v; want \"\", no warnings", lang, warns)
	}
}

// promptLanguage·agentLocale: language와 같은 스칼라 병합 규칙을 따른다.
func TestLoadConfigPromptLanguageAgentLocaleMerge(t *testing.T) {
	chdirTemp(t)
	writeGlobalConfig(t, `{"promptLanguage": "en", "agentLocale": "inherit"}`)
	writeFileT(t, LocalConfigFile, `{"maxRetries": 1}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got.PromptLanguage != PromptLanguageEn {
		t.Errorf("PromptLanguage = %q, want %q (전역 en, 로컬 미지정)", got.PromptLanguage, PromptLanguageEn)
	}
	if got.AgentLocale != AgentLocaleInherit {
		t.Errorf("AgentLocale = %q, want %q (전역 inherit, 로컬 미지정)", got.AgentLocale, AgentLocaleInherit)
	}

	writeFileT(t, LocalConfigFile, `{"promptLanguage": "ko", "agentLocale": "force"}`)
	got, err = LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got.PromptLanguage != PromptLanguageKo {
		t.Errorf("PromptLanguage = %q, want %q (로컬 명시 우선)", got.PromptLanguage, PromptLanguageKo)
	}
	if got.AgentLocale != AgentLocaleForce {
		t.Errorf("AgentLocale = %q, want %q (로컬 명시 우선)", got.AgentLocale, AgentLocaleForce)
	}
}

// promptLanguage·agentLocale 정규화: 알 수 없는 값은 기본값(ko·force)으로 바꾸고
// 경고를 남긴다. 빈 값·대소문자·공백 변형은 경고 없이 정리한다.
func TestNormalizePromptLanguageAgentLocale(t *testing.T) {
	tests := []struct {
		name    string
		got     string
		want    string
		warning bool
	}{
		{"promptLanguage ko", "ko", PromptLanguageKo, false},
		{"promptLanguage en", "en", PromptLanguageEn, false},
		{"promptLanguage empty defaults ko", "", PromptLanguageKo, false},
		{"promptLanguage case+space", "  EN ", PromptLanguageEn, false},
		{"promptLanguage unknown", "klingon", PromptLanguageKo, true},
	}
	for _, tt := range tests {
		if got, warns := NormalizePromptLanguage(tt.got); got != tt.want || (len(warns) > 0) != tt.warning {
			t.Errorf("NormalizePromptLanguage(%q) = %q, %v; want %q, warning=%v", tt.got, got, warns, tt.want, tt.warning)
		}
	}

	localeTests := []struct {
		got     string
		want    string
		warning bool
	}{
		{"force", AgentLocaleForce, false},
		{"inherit", AgentLocaleInherit, false},
		{"", AgentLocaleForce, false},
		{"  INHERIT ", AgentLocaleInherit, false},
		{"klingon", AgentLocaleForce, true},
	}
	for _, tt := range localeTests {
		if got, warns := NormalizeAgentLocale(tt.got); got != tt.want || (len(warns) > 0) != tt.warning {
			t.Errorf("NormalizeAgentLocale(%q) = %q, %v; want %q, warning=%v", tt.got, got, warns, tt.want, tt.warning)
		}
	}
}
