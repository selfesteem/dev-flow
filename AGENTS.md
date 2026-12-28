# AI Agent Operational Guidelines

This document provides mandatory operational guidelines for AI agents (opencode, claude subagents, etc.) working in this repository. Violating these guidelines may result in incorrect code generation and integration failures.

## 언어 및 런타임 (Language & Runtime)

- 이 프로젝트는 **Go 언어 전용**입니다. Node.js, TypeScript, JavaScript 파일을 생성하지 말 것
- `go.mod`의 module 경로는 `github.com/selfesteem/dev-flow`입니다
- 패키지 추가 시 `go get` 명령을 사용하고 `go.sum`을 함께 커밋하라
- 프로젝트 빌드: `go build -o dev-flow .`
- 프로젝트 실행: `go run .` 또는 `./dev-flow`

## 아키텍처 패턴 (Architecture Patterns)

### Bubbletea Elm Architecture

TUI는 Bubbletea의 **Elm Architecture(Model/Update/View)**를 따릅니다:

- **상태 변경은 반드시 `tea.Msg`를 통해 `Update()` 함수에서 처리**해야 합니다
- 직접 상태를 mutation하지 말고 **새 `Model` 값을 반환**하라
- **비동기 작업은 `tea.Cmd`로 감싸서 반환**하라
- **Go routine에서 TUI 업데이트 시 `programInstance.Send()` 사용**하라

### 예시: 올바른 상태 변경 패턴

```go
// 올바름: 새 Model 반환
func (m MainModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    switch msg := msg.(type) {
    case tea.KeyMsg:
        if msg.Type == tea.KeyEnter {
            m.Input = "" // Model 자체 변경
            return m, nil
        }
    }
    return m, nil
}

// 올바름: 비동기 작업은 tea.Cmd 반환
func (m MainModel) startAgent() tea.Cmd {
    return func() tea.Msg {
        // 비동기 작업 수행
        return AgentFinishedMsg{...}
    }
}
```

## 디렉토리 구조 준수 (Directory Structure)

비즈니스 로직은 `internal/` 패키지에 배치하라:

```
internal/
├── agent/
│   ├── agent.go         # 실행 엔진 (Execute/RunAgentContext, 파이프 드레인 후 Wait, ANSI 필터)
│   ├── adapter.go       # AgentAdapter/GenericAdapter·CommandSpec·AgentResult [Stage3]
│   ├── claudestream.go  # Claude 실시간 출력(stream-json)을 진행 줄과 최종 답으로 분리
│   ├── linesink.go      # 실행 라인 싱크 — .dev-flow/logs/executions/{id}.log 보존 + 화면용 정제 [Stage4]
│   ├── plan_schema.go   # Architect 기획서 최소 스키마 검증 ValidatePlan [Stage5]
│   ├── preverify.go     # 로컬 사전 검증 RunPreVerify (sh 명령 순차 실행·타임아웃·프로세스 그룹 kill, P2-1)
│   ├── verdict.go       # Verifier 구조화 판정 ParseVerdict — JSON 우선·문자열 폴백 [Stage5]
│   ├── process_unix.go  # 프로세스 그룹 종료 (Unix)
│   └── process_windows.go # Windows no-op 폴백
├── workflow/            # 파이프라인 순수 도메인 [Stage3·4] (I/O·프로세스·TUI 의존 없음)
│   ├── workflow.go      # Engine·Decision·전이표·피드백 생성
│   ├── domain.go        # Task/Step/Execution 도메인 모델 (세션 v2 직렬화)
│   ├── retry.go         # 재시도 정책 명시화 (FailureKind·조건부 Builder 재시도)
│   ├── wizard.go        # 위자드 답변 파싱·커밋 메시지 생성
│   └── prompts.go       # 에이전트 프롬프트 (requirement 파라미터화, 스냅샷 테스트 고정)
├── session/             # 세션 저장소 (Repository) [Stage3]
│   └── session.go       # JSON 원자적 쓰기·v2 스키마(tasks/steps/executions)·PID 생존 검증
├── events/              # 구조화 이벤트 [Stage4]
│   ├── events.go        # JSONL 싱크 .dev-flow/logs/events.jsonl (민감값 제거, 크기 회전)
│   └── linesink.go      # 실행 로그 라인 싱크 (원본/정제 라인 병행 기록)
├── git/                 # Git 안전성 서비스 [Stage2]
│   ├── git.go           # status 파싱·민감 감지·명시적 스테이징·push 사전 검증
│   ├── checkpoint.go    # 작업 시작 시점 스냅샷·인덱스 복원·선택적 롤백 (P1-2, 옵션 B)
│   ├── commit.go        # 커밋 검토·실행 (민감 제외·staged 재검사·런타임 산출물 자동 제외)
│   └── diff.go          # 커밋 대상 diff·--stat 계산 (HEAD 기준, index 불변, 200KB 상한)
├── config/
│   ├── config.go        # 설정 로드 (3단계 병합: Default→Global→Local)·preVerify/timeouts 정규화
│   └── session.go       # session.Repository 하위호환 래퍼 (Deprecated)
├── context/
│   └── context.go       # Git/프로젝트 컨텍스트 수집
├── layout/
│   ├── layout.go        # TUI 레이아웃 구성
│   ├── logpanel.go      # 로그 뷰포트 (viewport)
│   └── inputpanel.go    # 입력 폼·버튼 그룹 (HITL/커밋 검토/Push/세션복구/재시도)
├── model/
│   ├── state.go         # Stage enum 및 상태 타입
│   ├── progress.go      # 실행 중 경과·무출력 추적 + StallDue/Exceeded (P2-2)
│   └── messages.go      # tea.Msg 타입 정의
└── logger/
    └── logger.go        # 에러 로깅 (.dev-flow/logs/dev-flow-error.log)
```

### 파일별 책임

- **main.go**: 진입점, 초기화, `tea.Program` 생성
- **mainmodel.go**: `MainModel` 구조체 — tea.Msg 디스패치·UI 전용 (파이프라인 판정은 workflow에 위임)
- **internal/agent/**: 외부 CLI 실행 엔진·어댑터, 기획서 스키마 검증, Verifier 판정 파싱
- **internal/workflow/**: 파이프라인 순수 도메인 — 전이 판정·재시도 정책·프롬프트 (단일 출처)
- **internal/session/**: 세션 저장소 (`.dev-flow/state.json` v2)
- **internal/events/**: 구조화 이벤트 JSONL(`.dev-flow/logs/events.jsonl`)·실행 로그 싱크
- **internal/git/**: 민감 파일 감지·명시적 스테이징·커밋 실행·push 사전 검증
- **internal/config/**: 설정 로드(`config.go`), 세션 하위호환 래퍼(`session.go`, Deprecated)
- **internal/layout/**: TUI 레이아웃 컴포넌트
- **internal/model/**: 상태 타입, 메시지 타입
- **internal/logger/**: 에러 로깅 유틸리티
- **internal/context/**: Git/프로젝트 컨텍스트 수집
- **rag/**: RAG 스토어·임베더(ONNX/TF-IDF 폴백)·유사도 검색

## 설정 파일 (Configuration)

### 사용자 설정

사용자 설정은 **`.dev-flow/config.json` (JSON) 형식**입니다. **.js 파일로 생성하지 말 것**:

```json
{
  "maxRetries": 3,
  "gitAutoCommit": true,
  "gitAutoPush": false,
  "includeGitContext": true,
  "maxFeedbackBytes": 8000,
  "agents": {
    "architect": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"],
      "promptInput": "stdin"
    },
    "builder": {
      "name": "OpenCode",
      "cmd": "opencode",
      "args": ["run", "--agent", "build", "--auto", "\"{prompt}\"", "-f", "{filename}"],
      "usePty": true
    },
    "verifier": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "--dangerously-skip-permissions", "{prompt}"],
      "promptInput": "stdin"
    }
  },
  "preVerify": {
    "enabled": false,
    "commands": ["go test ./...", "go vet ./..."],
    "stopOnFirstFailure": true,
    "timeoutSeconds": 60,
    "maxFeedbackBytes": 8000
  },
  "checkpoint": {
    "enabled": true
  },
  "timeouts": {
    "stallSeconds": 0,
    "stages": {
      "architect": 0,
      "builder": 0,
      "verifier": 0
    }
  }
}
```

### 실행 제어 설정 키 (P0-2, P1-2, P2-1, P2-2)

- **`promptInput`** (에이전트별, P0-2): `"arg"`(기본) / `"stdin"` / `"file"`. claude 계열은 `"stdin"` 기본. `"arg"` 모드에서 32KB 초과 시 임시 파일(`"file"`)로 자동 폴백해 Linux `MAX_ARG_STRLEN` 초과 방지 (`stdin` + `usePty: true` 조합은 거부됨).
- **`| tee {filename}` 처리 (P0-1)**: args의 `| tee {filename}` 래핑은 `GenericAdapter`가 `CommandSpec.OutputFile`로 전환하여 Go 엔진이 stdout을 직접 파일에 기록하며 프로세스 exit code를 온전히 보존함.
- **`preVerify`** (P2-1, 선택): Builder 종료 후 Verifier 호출 전 로컬 툴체인(테스트/린트 등) 순차 실행. 실패 시 Verifier LLM을 호출하지 않고 Builder 즉시 재시도.
- **`checkpoint`** (P1-2, 기본 `true`): Builder 시작 전 작업 Git 스냅샷 생성. 중단 시 `[작업 롤백]` / `[변경 유지]` 선택.
- **`timeouts`** (P2-2): `stallSeconds` 무응답 시 사용자 확인(`[계속 대기]` / `[강제 종료 후 재시도]`), `stages` 단계별 초과 시 자동 종료 후 `FailureTimeout` 재시도.
- **`maxFeedbackBytes`** (최상위, 기본 8000, `0`=무제한): 재시도 피드백(Verifier 폴백 원문·빌드 에러 로그 등) 크기 상한 — 초과분은 UTF-8 경계에서 절단 후 실행 로그 참조 마커로 대체 (27번 설계 A2).

### 기본 설정

기본 설정은 `internal/config/config.go`의 `DefaultConfig()`를 참조하라.

### 에이전트 설정 키

- `architect`: Claude Code (기획서 생성)
- `builder`: OpenCode (코드 구현)
- `verifier`: Claude Code (구현 검증)

## 파이프라인 3단계 구조 (3-Stage Pipeline)

### Phase 1 (Architect)
- **실행**: `claude --print`로 JSON 기획서 생성 (stdin 프롬프트 주입 및 `OutputFile` 직접 기록)
- **출력**: `.dev-flow/plans/AI_PLAN_{YYYYMMDD}_{hash}_TEMP.json`
- **목적**: 사용자 요구사항을 구조화된 JSON 기획서로 변환
- **출력 계약 [Stage5]**: HITL 진입 전 `ValidatePlan`(`internal/agent/plan_schema.go`)이 최소 스키마 검증 — 최상위 JSON 객체(코드펜스 관용 제거), `title` 비어있지 않음, `tasks`/`implementation_steps` 중 하나라도 1개 이상
  - 검증 실패 시: **원문을 `.dev-flow/plans/{같은이름}.raw.txt`로 반드시 보존** 후 스키마 오류 피드백을 첨부해 재시도. `.raw.txt`는 진단물이므로 git 커밋 대상에서 제외(`internal/git/commit.go` 필터)
  - 재시도 예산 소진 시: 중단하지 않고 HITL로 진입해 `[기획수정]`으로 유도
  - 검증 성공 시: HITL에 `title`/`summary` 미리보기 표시
- **비정상 종료 시**: 스폰 실패/설정 오류는 즉시 중단, 그 외 크래시는 `[다시 시도]` / `[중단]` 선택 대기

### HITL (Human-in-the-Loop)
사용자가 승인/수정/중단 선택:
- **[실행/승인]**: 기획서 승인하고 Phase 2 진행
- **[기획수정]**: 기획서 수정 후 재검토
- **[작업중단]**: 작업 중단

### Phase 2 (Builder)
- **체크포인트 스냅샷 [P1-2]**: Builder 시작 전 Git 스냅샷(`internal/git/checkpoint.go`) 자동 생성. 작업 중단 시 `[작업 롤백]` / `[변경 유지]` 선택 지원
- **실행**: `opencode run`으로 코드 구현 (PTY 모드)
- **입력**: Phase 1에서 생성된 기획서 파일 (`-f {filename}`)
- **목적**: 기획서 기반 실제 코드 구현

### 로컬 사전 검증 Gate (P2-1, 선택)
`preVerify.enabled: true`이고 `commands`가 정의된 경우 Builder 완료 직후 Verifier LLM 호출 전에 로컬 명령 실행:
- 모든 명령 성공 시: Phase 3 (Verifier)로 정상 진입
- 명령 실패/시간 초과 시: **Verifier LLM 호출을 생략**하고 명령·exit 코드·출력 꼬리를 피드백으로 Builder를 즉시 재시도 (공유 예산 소진 시 `[다시 시도]` / `[중단]` 선택)

### Phase 3 (Verifier)
- **실행**: `claude --print`로 구현 검증 (stdin 프롬프트 주입)
- **무응답 감지 및 타임아웃 [P2-2]**: 무응답 지속 시 `[계속 대기]` / `[강제 종료 후 재시도]` 선택, 단계 제한시간 초과 시 프로세스 그룹 종료 후 재시도
- **판정 [Stage5]**: `ParseVerdict`(`internal/agent/verdict.go`)가 구조화 판정 우선 — 출력 뒤부터 `{` 위치마다 `{"passed", "issues", "fix_requests", "evidence"}` JSON 후보를 파싱(접두 텍스트가 붙은 객체도 인식). JSON 판정이 문자열 오판보다 우선하며, 유효 JSON이 없을 때만 기존 문자열 규칙(어느 라인이든 `VERIFICATION_PASSED` 포함)으로 폴백(구형 Claude CLI 호환)
- **실패 처리**: 피드백을 Requirement에 추가하여 Builder 재시도 (최대 `MaxRetries`) — JSON 판정 실패 시 피드백은 구조화 항목(이슈/수정 요청/근거)으로 구성되며 전체 원문은 `.dev-flow/logs/executions/{실행ID}.log`에 보존
- **재시도 예산 소진 시 [Stage4]**: 자동 중단하지 않고 TUI에서 `[다시 시도]` / `[중단]` 선택

## 코드 작성 규칙 (Coding Guidelines)

### ANSI 이스케이프 코드 처리

외부 에이전트(claude, opencode) 출력의 터미널 제어 시퀀스를 자동으로 필터링해야 합니다:

- `internal/agent/agent.go`의 `stripHarmfulAnsi()` 활용
- 화이트리스트 방식이 아닌 블랙리스트 방식으로 필터링
- Claude 이벤트에서 꺼낸 문자열은 JSON 해석 뒤에 `sanitizeLive()`로 한 번 더 거른다. 진행 줄(`AgentOutputMsg.Progress`)은 판정·한도 감지에 넣지 말 것

### 세션 복구 (Session Recovery)

- `.dev-flow/state.json`이 존재하면 자동 이어 실행하지 않고 `[이어서 진행]` / `[초기화하고 새로 시작]` 확인 버튼 표시 (중복 실행 방지)
- Linux에서는 기록된 PID로 이전 프로세스 생존 여부를 검증해 경고 표시
- 세션 v2 스키마 [Stage4]: tasks/steps/executions 이력 저장
- 기획 승인 뒤에 멈춘 작업은 멈춘 단계(Builder·로컬 사전 검증·Verifier·커밋 검토)부터 이어간다. Architect를 자동으로 다시 실행하지 말 것 (`mainmodel_resume.go`)
- 초기화하려면 버튼으로 폐기하거나 파일 삭제

### Git 연동 (Git Integration)

- **`GitAutoCommit`**(커밋 여부)과 **`GitAutoPush`**(자동 푸시 여부)는 **독립 설정**
- `gitAutoCommit: false`이면 `gitAutoPush` 설정과 무관하게 push도 실행되지 않음
- `gitAutoCommit: true`이면 커밋 전 **변경 파일 검토(CONFIRM_COMMIT)**: 민감 파일(`.env`, `.env.*`, 키 파일 등) 경고 후 명시적 스테이징에서 제외 — 신규 디렉터리도 파일 단위 검사, 이미 stage된 민감 파일이 있으면 커밋 중단 후 unstage 안내
- `gitAutoCommit: true, gitAutoPush: false`이면 커밋 후 TUI에서 `[Push to remote]` / `[Skip]` 선택 (push 전 origin/브랜치/upstream 사전 검증)
- Git 저장소가 아닌 경로에서 실행 시 `gitAutoCommit`이 자동으로 비활성화됨

### 기획서 파일명 및 커밋 메시지 (Plan File Naming & Commit Message)

- `.dev-flow/plans/AI_PLAN_{YYYYMMDD}_{hash}_TEMP.json` 형식으로 생성
- 완료(검증 통과) 시 `AI_PLAN_{YYYYMMDD}_{slug}.json`으로 리네임 (`SummarizePlanFilename`: slug → ASCII 제목 → 해시 → `plan`, 충돌 시 `_2`…)
- 커밋 메시지는 파일명이 아닌 기획서 JSON의 `title` 필드를 직접 참조하여 `feat: {title}`로 생성 (P1-1)

### 로그 파일 (Log Files)

- 에러 로그: `.dev-flow/logs/dev-flow-error.log` (`internal/logger/logger.go`)
- 파이프라인 구조화 이벤트 [Stage4]: `.dev-flow/logs/events.jsonl` (JSONL, 민감값 제거·크기 회전, `internal/events/`)
- 에이전트 실행 원문 로그 [Stage4]: `.dev-flow/logs/executions/{실행ID}.log`

### 세션 디렉토리 (Session Directory)

- `.dev-flow/sessions/` 디렉토리: `[중단]`한 작업의 멈춘 단계 저장 (`{업무 폴더명}.json`, 커밋 제외)

## 빌드 및 테스트 (Build & Test)

### 빌드 (Build)

```bash
go build -o dev-flow .
```

### 실행 (Run)

```bash
go run .
# 또는
./dev-flow
```

### 테스트 (Test)

```bash
go test ./...
```

### Lint (Lint)

```bash
go vet ./...
```

**오류 없음을 확인하라.**

### 이 저장소의 커밋 메시지 (Commit Messages)

- 제목은 **영어**로, 본문은 **한국어**로 쓴다

```
docs: add commit message rule

커밋 제목은 영어, 본문은 한국어로 쓰는 규칙을 추가한다.
```

이 규칙은 **dev-flow 저장소에 직접 커밋할 때**만 적용된다. dev-flow가 사용자 프로젝트에 만드는 커밋 메시지(`feat: {title}`)는 위 "기획서 파일명 및 커밋 메시지"를 따른다.

## 의존성 (Dependencies)

```
github.com/charmbracelet/bubbletea  # TUI 프레임워크 (Elm Architecture MVU 패턴)
github.com/charmbracelet/lipgloss    # 터미널 스타일링
github.com/charmbracelet/bubbles    # TUI 컴포넌트 (textarea, viewport, spinner, key)
github.com/gen2brain/beeep          # 데스크톱 알림
github.com/creack/pty               # PTY 기반 에이전트 실행 (usePty)
```

## 주요 주의사항 (Important Notes)

### 로케일 (Locale)

한국어 출력을 위해 `LANG=ko_KR.UTF-8` 강제 설정됨:

```go
os.Setenv("LANG", "ko_KR.UTF-8")
os.Setenv("LC_ALL", "ko_KR.UTF-8")
```

### 마우스 지원 (Mouse Support)

마우스 클릭 지원이 활성화됨:

```go
tea.WithMouseCellMotion()
```

### TUI 조작 (TUI Controls)

- **요구사항 입력**: Enter로 제출, Shift+Enter로 멀티라인 입력
- **HITL 승인**: Tab으로 버튼 이동, Enter로 선택 — PlanInvalid 재시도 후에도 `[기획수정]` 포커스 유지
- **마우스 지원**: 버튼 직접 클릭 가능
- **로그 필터**: Enter로 필터 적용, Escape로 초기화
- **커밋 검토 (CONFIRM_COMMIT)**: `[커밋 진행]` / `[메시지 수정]` / `[커밋 생략]` — 민감 파일은 스테이징에서 제외. `alt+d`로 전체 diff 보기/닫기(HEAD 기준·커밋 대상만·200KB 상한, Esc로도 닫기). `[메시지 수정]`은 여러 줄 편집(Enter=저장 / `alt+enter`·`ctrl+j`=줄바꿈 / Esc=취소, 공백 저장 시 기본 메시지 복귀) — 수정 메시지는 세션에 저장하지 않고 커밋 실패 후 재시도에도 유지
- **Push 확인 (CONFIRM_PUSH)**: `[Push to remote]` / `[Skip]` — Tab/Enter/마우스 클릭
- **세션 복구 확인**: `[이어서 진행]` / `[초기화하고 새로 시작]` (`[중단]`한 작업은 시작 시 `[이어서 진행]` / `[나중에]`)
- **재시도 예산 소진**: `[다시 시도]`(예산 연장, 세션에 저장) / `[중단]`
- **Builder 사용량 한도**: `[다시 시도]` / `[{에이전트}로 이어서 진행]`(Planner 역할의 에이전트로 같은 단계를 이어받음, 이번 작업에만) / `[중단]`
- **작업 롤백 확인 (P1-2)**: `[작업 롤백]` / `[변경 유지]` — Builder가 변경한 작업을 시작 시점 체크포인트로 되돌리거나 유지 (작업 중단 시)
- **무응답 감지 (P2-2)**: `[계속 대기]` / `[강제 종료 후 재시도]` — 에이전트 무응답 지속 시 프로세스는 실행을 유지한 채 사용자에게 선택권 제공

## 위반 사례 (Violation Examples)

### ❌ 잘못된 접근

```go
// 잘못됨: 직접 상태 mutation
func (m MainModel) handleInput(msg tea.KeyMsg) {
    m.Input += msg.String()
}

// 잘못됨: Node.js 파일 생성
// src/config.js

// 잘못됨: .js 설정 파일
// dev-flow.config.js
```

### ✅ 올바른 접근

```go
// 올바름: 새 Model 반환
func (m MainModel) handleInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
    m.Input += msg.String()
    return m, nil
}

// 올바름: Go 파일 생성
// internal/config/config.go

// 올바름: JSON 설정 파일
// .dev-flow/config.json
```

---

**이 가이드라인을 준수하지 않을 경우, AI 에이전트의 작업물이 프로젝트에 통합되지 않을 수 있습니다.**

---

## Contributing (English)

This section is the English contributor guide. The Korean sections above
remain the authoritative project guidelines; nothing above changes because
of this section.

### Build and run

```sh
go build -o dev-flow .   # build the binary
./install.sh             # optional: install to PATH
./dev-flow               # run the TUI
```

External CLIs are required: `claude` (architect/verifier) and `opencode`
(builder). dev-flow drives them as subprocesses.

### Test and lint

```sh
go test ./...    # full suite (includes i18n catalog and rendering tests)
gofmt -l .       # must print nothing
go vet ./...     # must pass
```

### i18n rules for user-facing strings

- Add every new user-facing string to **both** catalogs:
  `internal/i18n/messages_ko.go` and `internal/i18n/messages_en.go`.
  Keep the ko value byte-identical to the legacy screen so existing tests
  keep passing.
- Key format is `area.meaning` in lowerCamelCase, e.g. `button.approve`,
  `help.attach`, `cmd.versionDesc`, `idle.reviewCount`. Subcommand CLI
  prefixes: `clean.`, `update.`, `kbcli.`, `review.`.
- `TestCatalogParity` (internal/i18n) fails on missing keys and on
  format-verb count/order mismatches. `TestEnglishScenarioNoHangul`
  (mainmodel_i18n_scenario_test.go) fails if any Hangul leaks into the en
  screen.
- Do **not** put data contracts in the UI catalog: `events.jsonl` event
  names, `_RESULT.json` keys, session `pendingDecision` values, log
  categories, and `LogError` bodies stay fixed regardless of language.
- Agent prompts (Architect/Planner/Builder/Verifier/Curator and derived
  strings such as retry feedback headers) are not UI strings either —
  their language is selected by the separate `promptLanguage` option
  (`ko`|`en`), not the UI catalog. See `docs/i18n-policy.md`.

### Comment language policy

- Write new code comments in **English**.
- Existing Korean comments are translated package by package, in separate
  comment-only PRs. Priority: package doc and exported identifiers first,
  then `rag/`, `internal/agent/`, `internal/workflow/` (done), then the
  rest (root `mainmodel*`, `internal/config`, `internal/git`,
  `internal/update`, `internal/housekeeping`, `internal/knowledge`, …).
- A translation PR changes comments only — no string literals,
  identifiers, build tags, or `//go:` directives. Quoted data-contract
  literals (button labels, feedback headers, stage markers) stay as-is in
  the original Korean inside comments.
- Korean inside test `t.Run` names and expected values is intentional: it
  verifies the ko catalog. Do not translate test files.
- Track remaining work with `scripts/count-korean-comments.sh` (exit code
  is always 0; it is a progress tracker, not a CI gate).

### Commit messages

- Write the subject line in **English** and the body in **Korean**.
- This applies to commits made to this repository, not to the messages
  dev-flow generates in a user's project (`feat: {title}`).

### Docs

- `docs/` design documents, `CLAUDE.md`, and `README.ko.md` are written in
  Korean and stay Korean.
- `README.md` is the English readme.