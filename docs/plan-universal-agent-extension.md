# dev-flow 범용 공개(Open Ecosystem)를 위한 에이전트 확장 기획서

> **문서 ID**: PLAN-20261123-UNIVERSAL-AGENT  
> **작성일**: 2026-11-23  
> **상태**: 승인 대기 (Draft)  
> **대상 패키지**: `internal/config`, `internal/agent`, `internal/model`, `internal/workflow`, `mainmodel`  
> **목적**: 특정 3개 CLI(Claude, OpenCode, Agy) 종속성을 완전히 탈피하고, 사용자가 임의의 AI CLI(Aider, Codex, Copilot, 로컬 LLM, 사내 스크립트 등)를 플러그인처럼 자유롭게 조합·전환할 수 있는 범용 오픈소스 개발 자동화 프레임워크 구축.

---

## 1. 비전 및 핵심 철학

`dev-flow`가 공개 소프트웨어(Open-Source Software)로 자리잡기 위해서는 개발자마다 서로 다른 AI CLI 환경과 선호도를 유연하게 수용할 수 있어야 합니다.

* **"역할(Role)과 실행자(Provider)의 완전한 분리"**: 파이프라인 엔진은 오직 `Architect(기획)`, `Builder(구현)`, `Verifier(검증)`라는 추상화된 논리적 역할만 이해하며, 실제 어떤 CLI가 그 역할을 수행하는지는 설정에 의해 완전히 교체 가능해야 합니다.
* **"무설치에 가까운 제로 컨피그(Zero-Config) 디스커버리"**: 시스템 `PATH`에 설치된 AI CLI 도구를 자동으로 감지하여 사용자에게 추천 프리셋을 즉시 제안합니다.
* **"선언형 매니페스트(Declarative Manifest)"**: 코드 수정 없이 JSON/YAML 설정만으로 새로운 CLI 도구를 1분 만에 파이프라인에 등록할 수 있어야 합니다.

---

## 2. 핵심 아키텍처 설계

```mermaid
flowchart TD
    subgraph CoreEngine["dev-flow 파이프라인 코어 엔진"]
        RoleArch["Role: Architect (기획)"]
        RoleBuild["Role: Builder (구현)"]
        RoleVerif["Role: Verifier (검증)"]
    end

    subgraph UniversalAdapter["범용 입출력 어댑터 (Universal Agent Adapter)"]
        ArgMode["인자 주입 (arg)"]
        StdinMode["표준입력 주입 (stdin)"]
        FileMode["임시파일 주입 (file)"]
    end

    subgraph AgentRegistry["에이전트 매니페스트 레지스트리"]
        PresetAgy["Antigravity (agy)"]
        PresetClaude["Claude Code (claude)"]
        PresetOpenCode["OpenCode (opencode)"]
        PresetAider["Aider (aider)"]
        PresetCopilot["GitHub Copilot CLI"]
        PresetCustom["사내 맞춤 Script / Docker"]
    end

    RoleArch --> UniversalAdapter
    RoleBuild --> UniversalAdapter
    RoleVerif --> UniversalAdapter

    UniversalAdapter --> AgentRegistry
```

---

### ① 역할(Role) 기반의 메시징 디커플링

현재 `mainmodel.go`에 존재하는 CLI 이름 하드코딩(`switch msg.Agent { case "claude": ... case "opencode": ... }`)을 완전히 걷어내고, 불변의 파이프라인 단계인 `Role`로 메시지와 상태 전이를 표준화합니다.

```go
// internal/model/messages.go
type AgentDoneMsg struct {
    Role     workflow.StepKind // StepArchitect | StepBuilder | StepVerifier
    AgentKey string            // 매니페스트 상의 키 ("agy", "aider", "custom-script")
    ExitCode int
    ErrorLog string
}
```

* **효과**: Builder로 `opencode` 대신 `aider`, `claude`, `copilot` 중 무엇을 사용하더라도 파이프라인의 다음 단계(Verifier)로 자연스럽게 전이됩니다.

---

### ② 선언형 에이전트 매니페스트 (Agent Manifest) 스키마

외부 에이전트 CLI들이 프롬프트를 수신하고 실행되는 방식의 차이를 표준화된 JSON 스키마로 정의합니다:

```json
{
  "name": "Aider AI Pair Programmer",
  "cmd": "aider",
  "args": ["--yes", "--message", "{prompt}"],
  "inputMode": "arg",
  "usePty": true,
  "env": {
    "AIDER_MODEL": "claude-3-7-sonnet"
  },
  "supportedRoles": ["builder"]
}
```

#### `inputMode` 지원 유형:
1. **`arg`**: CLI 인자 치환 (`"{prompt}"`, `"{filename}"`).
2. **`stdin`**: 대용량 프롬프트를 표준 입력 스트림으로 파이프 주입 (Linux `MAX_ARG_STRLEN` 한계 회피).
3. **`file`**: 임시 파일(`/tmp/prompt-*.txt`)에 프롬프트를 저장한 뒤 해당 경로를 `{prompt_file}`로 전달.

---

### ③ 범용 에이전트 어댑터 (Universal Agent Adapter)

[internal/agent/adapter.go](internal/agent/adapter.go)의 `GenericAdapter`를 범용 매니페스트 처리 엔진으로 확장합니다:

```go
type UniversalAdapter struct{}

func (UniversalAdapter) BuildCommand(cfg config.AgentConfig, req RunRequest) (CommandSpec, error) {
    args := make([]string, len(cfg.Args))
    copy(args, cfg.Args)

    spec := CommandSpec{
        Cmd:    cfg.Cmd,
        UsePty: cfg.UsePty,
        Env:    cfg.EnvList(),
    }

    switch cfg.InputMode {
    case "stdin":
        spec.StdinData = []byte(req.Prompt)
        spec.Args = replacePlaceholders(args, "", req.Filename)
    case "file":
        tmpPath, err := writeTempPrompt(req.Prompt)
        if err != nil {
            return CommandSpec{}, err
        }
        spec.Args = replacePlaceholders(args, tmpPath, req.Filename)
        spec.CleanupFile = tmpPath
    default: // "arg"
        spec.Args = replacePlaceholders(args, req.Prompt, req.Filename)
    }

    return spec, nil
}
```

---

### ④ 로컬 AI CLI 자동 감지 (Auto-Discovery)

설정 경험을 극대화하기 위해, 시작 시 사용자의 시스템에 설치되어 있는 CLI를 자동 탐색합니다.

```go
// internal/config/discovery.go
package config

import "os/exec"

type DiscoveredAgent struct {
    Key       string
    Name      string
    Path      string
    Available bool
    DefaultRole string
}

func DiscoverInstalledAgents() []DiscoveredAgent {
    registry := []DiscoveredAgent{
        {Key: "agy", Name: "Antigravity CLI", DefaultRole: "verifier"},
        {Key: "claude", Name: "Claude Code", DefaultRole: "architect"},
        {Key: "opencode", Name: "OpenCode", DefaultRole: "builder"},
        {Key: "aider", Name: "Aider AI", DefaultRole: "builder"},
        {Key: "copilot", Name: "GitHub Copilot CLI", DefaultRole: "builder"},
    }

    for i, a := range registry {
        if path, err := exec.LookPath(a.Key); err == nil {
            registry[i].Path = path
            registry[i].Available = true
        }
    }
    return registry
}
```

---

## 3. 사용자 인터페이스 (TUI & UX) 혁신

### 1) 초기 실행 위자드 (Wizard) 자동 추천
첫 실행 시 감지된 CLI 목록을 기반으로 최적의 조합을 사용자에게 1초 만에 추천합니다:

```
⚙️ [위자드 5/5] 시스템에서 감지된 AI CLI 구성을 선택하세요:
  [✔] agy (Antigravity CLI) 발견: /usr/local/bin/agy
  [✔] claude (Claude Code) 발견: ~/.npm-global/bin/claude
  [✔] aider (Aider) 발견: ~/.local/bin/aider

추천 조합:
  1: [추천] 기획: Claude Code / 구현: Aider / 검증: Antigravity agy
  2: 올인원: Claude Code (기획·구현·검증 전체)
  3: 올인원: Antigravity agy (기획·구현·검증 전체)
  4: 수동 설정 (Custom)
선택 [1-4 / 기본값: 1]: 
```

### 2) 런타임 슬래시 커맨드 (`/agents`, `/set`)
작업 도중 에이전트를 바꾸고 싶을 때 언제든 터미널 입력창에 입력:
* `/agents`: 현재 단계별 에이전트 매핑 상태 출력
* `/set verifier agy`: Verifier를 즉시 `agy`로 교체
* `/set builder aider`: Builder를 즉시 `aider`로 교체
* `/set builder opencode`: Builder를 즉시 `opencode`로 복귀

### 3) 단축키 에이전트 피커 모달 (`alt+a`)
`alt+a` 입력 시 화면에 뜨는 경량 TUI 모달을 통해 키보드(↑/↓, Enter)로 에이전트 전환 가능.

---

## 4. 내장 기본 프리셋 사전 (Built-in Preset Registry)

초보 사용자가 복잡한 커맨드라인 플래그를 몰라도 바로 쓸 수 있도록 기본 내장될 프리셋 사양:

| 에이전트 Key | 이름 | 주요 역할 | 권장 플래그 / 실행 사양 | PTY |
|---|---|---|---|---|
| **`agy`** | Antigravity CLI | Verifier, Architect | `agy -p "{prompt}" --dangerously-skip-permissions` | `false` |
| **`claude`** | Claude Code | Architect, Builder | `claude --print --dangerously-skip-permissions "{prompt}"` | `false` |
| **`opencode`** | OpenCode | Builder | `opencode run --agent build --auto "{prompt}" -f {filename}` | `true` |
| **`aider`** | Aider AI | Builder | `aider --yes --message "{prompt}"` | `true` |
| **`copilot`** | Copilot CLI | Builder, Verifier | `github-copilot-cli ...` | `false` |
| **`custom`** | 사용자 정의 | 전 역할 | `scripts/my_agent.sh {prompt}` (stdin/file 지원) | 가변 |

---

## 5. 단계별 개발 일정 및 마일스톤

1. **Sprint 1 (디커플링)**: `AgentDoneMsg` 및 `mainmodel.go`의 역할(`StepKind`) 기반 리팩터링 (어떤 CLI를 넣어도 상태 전이 보장).
2. **Sprint 2 (매니페스트 및 어댑터)**: `config.AgentConfig` 스키마 확장 (`inputMode: stdin/arg/file`) 및 `UniversalAdapter` 구현.
3. **Sprint 3 (디스커버리 및 위자드)**: `exec.LookPath` 기반 CLI 감지 및 초기 위자드 추천 단계 추가.
4. **Sprint 4 (런타임 제어)**: `/agents`, `/set` 슬래시 커맨드 및 `alt+a` TUI 피커 모달 추가.
5. **Sprint 5 (문서화 및 공개)**: `README.md`에 외부 CLI 플러그인 작성 가이드 및 커뮤니티 템플릿 배포.
