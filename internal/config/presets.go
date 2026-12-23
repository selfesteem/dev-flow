package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
)

// 역할별 CLI 프리셋(설계 21 결정 사항). 프리셋은 DefaultConfig의 네 역할 값의
// 단일 출처다 — claude 계열·opencode builder 기본값은 프리셋과 바이트 단위로 같다.
// 사용자 선택은 /agents·alt+a 2단계 선택 UI(Task 3)에서 이 표를 기준으로 고른다.

// AgentRoles는 역할별 CLI 선택 대상 역할 키다(curator는 설계 21 비목표).
var AgentRoles = []string{"architect", "planner", "builder", "verifier"}

// AgentPresetNames는 선택 가능한 CLI 프리셋 이름이다.
var AgentPresetNames = []string{"claude", "opencode", "agy"}

// agentPresets는 role → name → 설정 표다.
// claude 계열은 promptInput=stdin, 나머지는 생략(arg) — 설계 21 promptInput 결정.
var agentPresets = map[string]map[string]AgentConfig{
	"architect": {
		"claude": {
			Name:        "Claude Code",
			Cmd:         "claude",
			Args:        []string{"--print", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"},
			PromptInput: PromptInputStdin,
		},
		"opencode": {
			Name: "OpenCode",
			Cmd:  "opencode",
			Args: []string{"run", "--auto", "\"{prompt}\"", "|", "tee", "{filename}"},
		},
		"agy": {
			Name: "Antigravity CLI",
			Cmd:  "agy",
			Args: []string{"-p", "\"{prompt}\"", "--dangerously-skip-permissions", "|", "tee", "{filename}"},
		},
	},
	"planner": {
		"claude": {
			Name:        "Claude Code",
			Cmd:         "claude",
			Args:        []string{"--print", "--model", "opus", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"},
			PromptInput: PromptInputStdin,
		},
		"opencode": {
			Name: "OpenCode",
			Cmd:  "opencode",
			Args: []string{"run", "--auto", "\"{prompt}\"", "|", "tee", "{filename}"},
		},
		"agy": {
			Name: "Antigravity CLI",
			Cmd:  "agy",
			Args: []string{"-p", "\"{prompt}\"", "--dangerously-skip-permissions", "|", "tee", "{filename}"},
		},
	},
	"builder": {
		"claude": {
			Name:        "Claude Code",
			Cmd:         "claude",
			Args:        []string{"--print", "--dangerously-skip-permissions", "\"{prompt}\""},
			PromptInput: PromptInputStdin,
		},
		"opencode": {
			Name:   "OpenCode",
			Cmd:    "opencode",
			Args:   []string{"run", "--agent", "build", "--auto", "\"{prompt}\"", "-f", "{filename}"},
			UsePty: true,
		},
		"agy": {
			Name: "Antigravity CLI",
			Cmd:  "agy",
			Args: []string{"-p", "\"{prompt}\"", "--dangerously-skip-permissions"},
		},
	},
	"verifier": {
		"claude": {
			Name:        "Claude Code",
			Cmd:         "claude",
			Args:        []string{"--print", "--dangerously-skip-permissions", "{prompt}"},
			PromptInput: PromptInputStdin,
		},
		"opencode": {
			Name: "OpenCode",
			Cmd:  "opencode",
			Args: []string{"run", "--auto", "\"{prompt}\""},
		},
		"agy": {
			Name: "Antigravity CLI",
			Cmd:  "agy",
			Args: []string{"-p", "{prompt}", "--dangerously-skip-permissions"},
		},
	},
}

// AgentPreset은 role·name에 해당하는 프리셋을 반환한다. 없으면 ok=false.
// Args는 복사본을 돌려 호출자의 변경이 내장 표를 오염시키지 않게 한다.
func AgentPreset(role, name string) (AgentConfig, bool) {
	byName, ok := agentPresets[role]
	if !ok {
		return AgentConfig{}, false
	}
	p, ok := byName[name]
	if !ok {
		return AgentConfig{}, false
	}
	p.Args = append([]string(nil), p.Args...)
	return p, true
}

// PlanAgentAsBuilder converts a plan-writing agent (Planner/Architect) into one
// that can run the Builder step. Those agents end with '| tee {filename}', which
// would overwrite the plan with the Builder's output, so the redirect is removed
// and everything else (model, flags, wrappers) is kept. If {filename} is still
// used some other way, the agent may write to the plan: the CLI's own Builder
// preset is used instead, and ok=false when there is none.
func PlanAgentAsBuilder(ac AgentConfig) (AgentConfig, bool) {
	if ac.Cmd == "" {
		return AgentConfig{}, false
	}
	n := len(ac.Args)
	args := ac.Args
	switch {
	case n >= 3 && args[n-3] == "|" && args[n-2] == "tee":
		args = args[:n-3]
	case n >= 4 && args[n-4] == "|" && args[n-3] == "tee" && (args[n-2] == "-a" || args[n-2] == "--append"):
		args = args[:n-4]
	}
	if argsHaveFilename(args) {
		return AgentPreset("builder", filepath.Base(ac.Cmd))
	}
	ac.Args = append([]string(nil), args...)
	ac.Fallbacks = nil
	return ac, true
}

// MatchAgentPreset은 ac와 Cmd·Args·UsePty·PromptInput까지 모두 일치하는 프리셋
// 이름을 반환한다(Name은 무시 — 표시 이름만 다른 설정은 같은 프리셋으로 본다).
// 일치하는 프리셋이 없으면 ""(사용자 설정).
func MatchAgentPreset(role string, ac AgentConfig) string {
	for name, p := range agentPresets[role] {
		if agentConfigEqual(p, ac) {
			return name
		}
	}
	return ""
}

func agentConfigEqual(a, b AgentConfig) bool {
	return a.Cmd == b.Cmd &&
		a.UsePty == b.UsePty &&
		normalizePromptInput(a.PromptInput) == normalizePromptInput(b.PromptInput) &&
		reflect.DeepEqual(a.Args, b.Args)
}

// normalizePromptInput은 빈 값을 기본 전달 방식(arg)으로 본다.
func normalizePromptInput(v string) string {
	if v == "" {
		return PromptInputArg
	}
	return v
}

// SetLocalAgent는 프로젝트 로컬 .dev-flow/config.json의 agents.{role}만 교체해
// 원자적으로(같은 디렉터리 임시 파일 → rename) 저장한다. 다른 키는 원시 JSON으로
// 보존해 전역/기본값이 로컬 파일에 굳는 일(설계 21 반목표)이 없게 한다.
// 파일이 없으면 {"agents":{role:…}}만 담아 새로 만든다. 깨진 JSON이면 덮어쓰지
// 않고 오류를 반환한다.
func SetLocalAgent(role string, ac AgentConfig) error {
	if !agentRoleKnown(role) {
		return fmt.Errorf("알 수 없는 역할: %s", role)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}
	localPath := filepath.Join(cwd, LocalConfigFile)

	root := map[string]json.RawMessage{}
	if data, readErr := os.ReadFile(localPath); readErr == nil {
		if jsonErr := json.Unmarshal(data, &root); jsonErr != nil {
			return fmt.Errorf("failed to parse local config at %s: %w", localPath, jsonErr)
		}
		// 파일 전체가 null(유효 JSON)이면 Unmarshal이 맵을 nil로 만든다 —
		// 보존할 키가 없으므로 빈 맵으로 취급한다(nil 맵 대입 패닉 방지).
		if root == nil {
			root = map[string]json.RawMessage{}
		}
	} else if !errors.Is(readErr, fs.ErrNotExist) {
		return fmt.Errorf("failed to read local config at %s: %w", localPath, readErr)
	}

	agents := map[string]json.RawMessage{}
	if raw, ok := root["agents"]; ok {
		if jsonErr := json.Unmarshal(raw, &agents); jsonErr != nil {
			return fmt.Errorf("failed to parse agents in %s: %w", localPath, jsonErr)
		}
		// "agents": null도 같은 이유로 nil 맵이 된다 — 역할만 새로 채운다.
		if agents == nil {
			agents = map[string]json.RawMessage{}
		}
	}
	// promptInput은 omitempty라 빈 값이면 키가 빠지고, 그러면 재로드 때 전역에서
	// 명시한 값(예: stdin)을 상속한다 — 항상 명시해 저장한다.
	ac.PromptInput = normalizePromptInput(ac.PromptInput)
	// fallbacks는 로컬 파일에 원래 있던 값만 보존한다(설계 23 §7). 인자로 온 값은
	// 메모리 병합 결과(전역 상속분 포함)일 수 있어 쓰지 않는다 — 로컬에 키가 없으면
	// 생략해 전역 fallbacks 상속을 유지한다.
	// 원문(raw) 그대로 옮겨 "fallbacks": [](대체 끔)도 보존한다 — omitempty 직렬화로
	// 빈 배열이 빠지면 전역 fallbacks가 다시 상속된다.
	ac.Fallbacks = nil
	encoded, err := json.Marshal(ac)
	if err != nil {
		return fmt.Errorf("failed to marshal agent config: %w", err)
	}
	if raw, ok := agents[role]; ok {
		var prev map[string]json.RawMessage
		if json.Unmarshal(raw, &prev) == nil {
			if fb, has := prev["fallbacks"]; has {
				var next map[string]json.RawMessage
				if err := json.Unmarshal(encoded, &next); err != nil {
					return fmt.Errorf("failed to re-read agent config: %w", err)
				}
				next["fallbacks"] = fb
				if encoded, err = json.Marshal(next); err != nil {
					return fmt.Errorf("failed to marshal agent config: %w", err)
				}
			}
		}
	}
	agents[role] = encoded
	root["agents"], err = json.Marshal(agents)
	if err != nil {
		return fmt.Errorf("failed to marshal agents: %w", err)
	}

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal local config: %w", err)
	}
	if err := writeFileAtomic(localPath, out); err != nil {
		return err
	}
	return nil
}

// writeFileAtomic은 data를 tmp에 쓴 뒤 rename으로 path를 교체한다.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("failed to create local config directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".config.*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("failed to write local config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("failed to close temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("failed to replace local config: %w", err)
	}
	return nil
}

func agentRoleKnown(role string) bool {
	for _, r := range AgentRoles {
		if r == role {
			return true
		}
	}
	return false
}
