package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeGlobalT는 격리된 전역 설정 파일을 쓴다(chdirTemp가 XDG_CONFIG_HOME을 임시로 둔다).
func writeGlobalT(t *testing.T, content string) {
	t.Helper()
	p := GlobalConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const globalVerifierWithFallbacks = `{
  "agents": {
    "verifier": {
      "name": "Antigravity CLI", "cmd": "agy", "args": ["-p", "{prompt}"],
      "fallbacks": [
        {"name": "agy GPT-OSS", "cmd": "agy", "args": ["-p", "{prompt}", "--model", "gpt-oss-120b-medium"]},
        {"name": "OpenCode GPT", "cmd": "opencode", "args": ["run", "{prompt}"]}
      ]
    }
  }
}`

func TestFallbacksInheritedWhenOmitted(t *testing.T) {
	chdirTemp(t)
	writeGlobalT(t, globalVerifierWithFallbacks)
	writeFileT(t, LocalConfigFile, `{"agents": {"verifier": {"args": ["-p", "{prompt}", "--dangerously-skip-permissions"]}}}`)

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	v := cfg.Agents["verifier"]
	if len(v.Fallbacks) != 2 {
		t.Fatalf("fallbacks = %d개, want 2 (전역 상속)", len(v.Fallbacks))
	}
	if !reflect.DeepEqual(v.Args, []string{"-p", "{prompt}", "--dangerously-skip-permissions"}) {
		t.Errorf("args = %v, want 로컬 값", v.Args)
	}
}

func TestFallbacksReplacedWhenSet(t *testing.T) {
	chdirTemp(t)
	writeGlobalT(t, globalVerifierWithFallbacks)
	writeFileT(t, LocalConfigFile, `{"agents": {"verifier": {"fallbacks": [{"cmd": "opencode", "args": ["run", "{prompt}"]}]}}}`)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if fb := cfg.Agents["verifier"].Fallbacks; len(fb) != 1 || fb[0].Cmd != "opencode" {
		t.Errorf("fallbacks = %+v, want 로컬 1개(opencode)", fb)
	}

	writeFileT(t, LocalConfigFile, `{"agents": {"verifier": {"fallbacks": []}}}`)
	cfg, err = LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if fb := cfg.Agents["verifier"].Fallbacks; len(fb) != 0 {
		t.Errorf("fallbacks = %+v, want 0개 (빈 배열 명시 = 대체 끔)", fb)
	}
}

func TestFallbacksOnNewAgentKey(t *testing.T) {
	chdirTemp(t)
	writeFileT(t, LocalConfigFile, `{"agents": {"reviewer": {"cmd": "agy", "args": ["-p"], "fallbacks": [{"cmd": "opencode", "args": ["run"]}]}}}`)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if fb := cfg.Agents["reviewer"].Fallbacks; len(fb) != 1 {
		t.Errorf("새 키의 fallbacks = %+v, want 1개", fb)
	}
}

func TestNormalizeAgentFallbacks(t *testing.T) {
	ok := AgentConfig{Cmd: "agy", Args: []string{"-p", "{prompt}"}}
	withFile := AgentConfig{Cmd: "agy", Args: []string{"-p", "{prompt}", "|", "tee", "{filename}"}}
	tests := []struct {
		name      string
		role      string
		fallbacks []AgentConfig
		wantCmds  []string
		wantWarn  int
	}{
		{"정상 항목 유지", "verifier", []AgentConfig{ok}, []string{"agy"}, 0},
		{"중첩 fallbacks 제거", "verifier", []AgentConfig{{Cmd: "agy", Args: []string{"-p"}, Fallbacks: []AgentConfig{ok}}}, []string{"agy"}, 1},
		{"cmd 빈 항목 제외", "verifier", []AgentConfig{{Args: []string{"-p"}}, ok}, []string{"agy"}, 1},
		{"architect는 {filename} 필수", "architect", []AgentConfig{ok, withFile}, []string{"agy"}, 1},
		{"planner도 {filename} 필수", "planner", []AgentConfig{ok}, nil, 1},
		{"verifier는 {filename} 불필요", "verifier", []AgentConfig{ok}, []string{"agy"}, 0},
		{"stdin+usePty 제외", "builder", []AgentConfig{{Cmd: "opencode", Args: []string{"run"}, UsePty: true, PromptInput: "stdin"}}, nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, warns := NormalizeAgentFallbacks(tt.role, AgentConfig{Cmd: "agy", Fallbacks: tt.fallbacks})
			var cmds []string
			for _, f := range got.Fallbacks {
				cmds = append(cmds, f.Cmd)
				if f.Fallbacks != nil {
					t.Errorf("중첩 fallbacks가 남음: %+v", f)
				}
			}
			if !reflect.DeepEqual(cmds, tt.wantCmds) {
				t.Errorf("남은 항목 = %v, want %v", cmds, tt.wantCmds)
			}
			if len(warns) != tt.wantWarn {
				t.Errorf("경고 %d개 %v, want %d", len(warns), warns, tt.wantWarn)
			}
			for _, w := range warns {
				if !strings.HasPrefix(w, "agents."+tt.role+".fallbacks[") {
					t.Errorf("경고 형식 = %q", w)
				}
			}
		})
	}
	// architect의 {filename} 항목은 유지되어야 한다
	got, _ := NormalizeAgentFallbacks("architect", AgentConfig{Cmd: "claude", Fallbacks: []AgentConfig{withFile}})
	if len(got.Fallbacks) != 1 {
		t.Errorf("architect {filename} 항목이 제외됨")
	}
}

func TestLoadConfigCollectsFallbackWarnings(t *testing.T) {
	chdirTemp(t)
	writeFileT(t, LocalConfigFile, `{"agents": {"verifier": {"fallbacks": [{"args": ["-p"]}]}}}`)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Warnings) != 1 || len(cfg.Agents["verifier"].Fallbacks) != 0 {
		t.Errorf("warnings = %v, fallbacks = %+v — want 경고 1개·항목 0개", cfg.Warnings, cfg.Agents["verifier"].Fallbacks)
	}
}

func TestCandidate(t *testing.T) {
	a := AgentConfig{Name: "base", Cmd: "agy", Fallbacks: []AgentConfig{{Cmd: "agy", Name: "one"}, {Cmd: "opencode", Name: "two"}}}
	if a.CandidateCount() != 3 {
		t.Errorf("CandidateCount = %d, want 3", a.CandidateCount())
	}
	c0, ok := a.Candidate(0)
	if !ok || c0.Name != "base" || c0.Fallbacks != nil {
		t.Errorf("Candidate(0) = %+v, %v — want base, Fallbacks nil", c0, ok)
	}
	if c2, ok := a.Candidate(2); !ok || c2.Name != "two" {
		t.Errorf("Candidate(2) = %+v, %v", c2, ok)
	}
	if _, ok := a.Candidate(3); ok {
		t.Error("Candidate(3) 범위 밖인데 ok")
	}
	if _, ok := a.Candidate(-1); ok {
		t.Error("Candidate(-1) 범위 밖인데 ok")
	}
}
