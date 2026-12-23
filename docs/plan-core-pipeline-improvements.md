# dev-flow 핵심 파이프라인 개선 개발 기획서

> **문서 ID**: PLAN-20261123-CORE-IMPROVEMENTS  
> **작성일**: 2026-11-23  
> **상태**: 구현 완료 (Implemented)  
> **대상 패키지**: `internal/agent`, `internal/workflow`, `internal/git`, `internal/model`, `mainmodel`  
> **목적**: 파이프라인 실행 엔진의 결함(P0), 안전성 및 로케일 문제(P1), 성능 및 안정성 최적화(P2)를 단계적으로 개선하여 예측 가능하고 신뢰할 수 있는 개발 자동화 파이프라인 구축.

---

## 구현 결과 요약 (2026-11-23)

| 과제 | 결과 | 실제 구현 결정 |
|---|---|---|
| P0-1 | 완료 | `| tee {filename}`은 어댑터에서 제거하고 `CommandSpec.OutputFile`로 전환 — stdout 원문을 파일에 기록한 뒤 exit code를 보존한다. 남은 임의 파이프(`| jq` 등)는 `sh -c` 유지 + `set -o pipefail 2>/dev/null;` 접두 |
| P0-2 | 완료 | `promptInput`(arg/stdin/file) 추가. arg 모드에서 32KB 초과 시 임시 파일로 자동 폴백, claude 계열 기본 에이전트는 stdin, **사용자가 정의한 에이전트는 promptInput 미지정 시 arg 유지**(상위 기본값 상속 안 함). `{prompt_file}`은 자동 폴백 억제, `stdin` + `usePty: true`는 명령 생성 시 거부 |
| P1-1 | 완료 | 파일명은 기존 `SummarizePlanFilename`(slug → ASCII 제목 → 해시 → `plan`)으로 이미 해결되어 있었으므로, 누락됐던 **title 기반 커밋 메시지**(`PlanTitle` → `workflow.CommitMessage`)만 연결 |
| P1-2 | 완료 | **옵션 B(Checkpoint 스냅샷) 채택** — `internal/git/checkpoint.go`에 구현. 인덱스는 `git read-tree <IndexSha>`로 정확 복원, 워킹 트리는 `.dev-flow`를 제외하고 복원, 중단 시 `[작업 롤백]` / `[변경 유지]` 선택 |
| P2-1 | 완료 | Builder exit 0 후 `preVerify.enabled && len(commands)>0`이면 Verifier 대신 `RunPreVerify`. 전부 통과 시 기존 Verifier, 실패 시 공유 예산으로 Builder 즉시 재시도. 별도 Stage 없이 `StageBuilder` 안의 `preVerifying` 하위 상태로 처리 |
| P2-2 | 완료 | 기획서의 "감지 시 SIGTERM"은 `claude --print`가 정상적으로도 오래 출력이 없어 오탐 위험이 있으므로 **사용자 선택 후 종료**로 변경. 단계 제한시간 초과는 자동 종료 후 `FailureTimeout`(재시도 허용)으로 같은 단계 재시도, Architect/Planner는 기존 `crash:architect` 선택 경로 재사용 |
| QA | 완료 | `gofmt -l .`(출력 없음), `go build ./...`, `go vet ./...`, `go test ./...`, `go test -race ./internal/agent/...` 통과. 커밋·푸시 없음 |

### QA 검증 출력 (발췌)

```
$ gofmt -l .          # 출력 없음
$ go build ./...      # 성공
$ go vet ./...        # 성공
$ go test ./... -count=1
ok  github.com/selfesteem/dev-flow                    7.222s
ok  github.com/selfesteem/dev-flow/internal/agent     1.943s
ok  github.com/selfesteem/dev-flow/internal/config    1.110s
ok  github.com/selfesteem/dev-flow/internal/events    0.004s
ok  github.com/selfesteem/dev-flow/internal/git       0.468s
ok  github.com/selfesteem/dev-flow/internal/knowledge 0.296s
ok  github.com/selfesteem/dev-flow/internal/knowledgecli 0.320s
ok  github.com/selfesteem/dev-flow/internal/layout    0.070s
ok  github.com/selfesteem/dev-flow/internal/model     0.003s
ok  github.com/selfesteem/dev-flow/internal/session   0.006s
ok  github.com/selfesteem/dev-flow/internal/workflow  0.005s
ok  github.com/selfesteem/dev-flow/rag                0.392s
```

```
$ go test ./internal/agent/ -run 'LargePrompt|PromptFileLarge' -count=1 -v
=== RUN   TestGenericAdapterLargePromptAutoFallsBackToFile
--- PASS: TestGenericAdapterLargePromptAutoFallsBackToFile (0.00s)
=== RUN   TestExecuteContextStdinLargePrompt
--- PASS: TestExecuteContextStdinLargePrompt (0.00s)
=== RUN   TestExecuteContextPromptFileLarge
--- PASS: TestExecuteContextPromptFileLarge (0.00s)
=== RUN   TestExecuteContextArgAutoFallbackLargePrompt
--- PASS: TestExecuteContextArgAutoFallbackLargePrompt (0.00s)
PASS
```
250KB 프롬프트를 `sh -c "wc -c"` 더미로 실제 실행해 stdin 경로와 arg 자동 폴백 경로 모두 E2BIG 없이 `256000` 바이트가 일치함을 확인했다.

```
$ go test . -run 'TestArchitectFalseWithTeeArgsReachesCrashChoice' -count=1 -v
=== RUN   TestArchitectFalseWithTeeArgsReachesCrashChoice
--- PASS: TestArchitectFalseWithTeeArgsReachesCrashChoice (0.03s)
PASS
```
`cmd: "false"` + `| tee {filename}` 형태의 더미 architect를 실제 실행해 exit≠0이 보존되고, 기획서 검증 실패가 아니라 `[다시 시도]/[중단]` crash 선택 UI로 진입함을 확인했다.

---

## 1. 추진 배경 및 목표

현재 `dev-flow`는 Bubbletea 기반의 Elm Architecture를 준수하며 3단계(Architect → HITL → Builder → Verifier) 파이프라인을 안정적으로 수행하고 있습니다. 그러나 코드베이스 전수 분석 결과, 파이프라인 신뢰성을 위협하는 몇 가지 임계 결함과 아키텍처 병목이 확인되었습니다:

1. **Exit Code 은폐 (P0)**: 쉘 파이프(`| tee`) 사용으로 인해 에이전트가 크래시되어도 `exit 0`으로 오판됨.
2. **인자 크기 한계 (P0)**: 환경변수(`DEV_FLOW_PROMPT`)를 통한 프롬프트 전달로 인해 Linux 커널 한계(`MAX_ARG_STRLEN` 128KB) 초과 시 크래시 발생.
3. **한글 제목 유실 (P1)**: 파일명 정제 로직에서 비ASCII 문자가 모두 제거되어 한글 제목이 무조건 `COMPLETED`로 치환됨.
4. **워킹 트리 오염 (P1)**: Builder 실패 또는 작업 중단 시 불완전하게 변경된 코드가 워킹 트리에 그대로 남아 롤백 수단 부재.
5. **검증 비용 과다 (P2)**: 사소한 구문 오류나 테스트 실패도 비싼 LLM(Verifier)을 호출하여 검증하므로 비용/시간 낭비 발생 (특히 PHP 등 인터프리터 환경).
6. **무한 대기 (P2)**: CLI의 프롬프트 입력 대기나 네트워크 블로킹에 대한 파이프라인 타임아웃 메커니즘 부재.

---

## 2. 세부 과제별 명세

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                            우선순위 로드맵                                    │
│                                                                             │
│  [P0: 엔진 무결성]      [P1: 안전성 & 로케일]     [P2: 비용 & 안정성 최적화]   │
│  • 쉘 파이프 제거      • 한글 Slug 보존          • 로컬 Pre-flight Gate     │
│  • Stdin/파일 전달     • 워크트리 격리/롤백      • Stall 감지 및 타임아웃    │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

### [P0] 엔진 무결성 확보 (즉시 수정)

#### 과제 P0-1: 쉘 파이프(`| tee`) 제거 및 순수 Go 파일 쓰기 전환
* **문제점**:
  - `GenericAdapter.BuildCommand`에서 파이프(`|`) 감지 시 `sh -c "cmd | tee file"`로 실행.
  - POSIX 쉘 특성상 앞단 명령이 실패해도 마지막 `tee`가 성공하면 `exit 0`을 반환하여 에러가 기획서 내용으로 둔갑함.
* **구현 방안**:
  1. `GenericAdapter`에서 `| tee` 쉘 래핑 제거.
  2. 순수 `exec.CommandContext` 직접 실행으로 전환.
  3. 기획서 파일 저장은 Go 엔진 레벨에서 `LineSink` 또는 `io.MultiWriter`를 통해 화면 출력과 파일 기록을 동시에 수행.
* **영향 파일**:
  - [internal/agent/adapter.go](internal/agent/adapter.go)
  - [internal/agent/agent.go](internal/agent/agent.go)

#### 과제 P0-2: 프롬프트 전달 방식 개선 (ARG_MAX / MAX_ARG_STRLEN 한계 극복)
* **문제점**:
  - 대용량 RAG 지식, 첨부 기획서, 실패 로그 누적 시 프롬프트가 Linux 단일 환경변수 크기 한계(128KB)를 초과해 `execve: Argument list too long` 에러 발생.
* **구현 방안**:
  1. `CommandSpec`에 `StdinData []byte` 및 `TempPromptFile string` 필드 추가.
  2. 프롬프트 크기가 32KB를 초과하거나 CLI가 지원하는 경우 표준 입력(stdin) 파이프 주입 또는 임시 파일(`/tmp/dev-flow-prompt-*.txt`) 생성 후 인자로 전달.
  3. 프로세스 종료 시 임시 파일 자동 정리.
* **영향 파일**:
  - [internal/agent/adapter.go](internal/agent/adapter.go)
  - [internal/agent/agent.go](internal/agent/agent.go)

---

### [P1] 안전성 확보 및 로케일 개선

#### 과제 P1-1: 한글 기획서 제목 보존 및 슬러그(Slug) 생성 개선
* **문제점**:
  - `agent.sanitizeFilename`이 `r > 127` 문자를 모두 `_`로 치환하여 한글 제목이 무조건 `COMPLETED`가 됨.
  - 파일명과 커밋 메시지가 중복/식별 불가 상태가 됨.
* **구현 방안**:
  1. Architect 프롬프트가 이미 생성하고 있는 영문 `slug` 필드를 파일명 생성에 우선 채택.
  2. slug 부재 시, UTF-8을 유지하거나 의미 있는 해시/단어 변환을 적용하고, 최소한 `AI_PLAN_{날짜}_{요구사항해시}` 형태를 보존하여 중복 및 덮어쓰기 방지.
  3. 커밋 메시지는 파일명이 아닌 기획서 JSON의 `title` 필드를 직접 참조하여 `feat: {title}`로 생성.
* **영향 파일**:
  - [internal/agent/agent.go](internal/agent/agent.go)
  - [internal/workflow/wizard.go](internal/workflow/wizard.go)
  - [mainmodel_plan.go](mainmodel_plan.go)

#### 과제 P1-2: Git 워킹 트리 오염 방지 및 작업 롤백 메커니즘
* **문제점**:
  - Builder가 작업 중 크래시되거나 사용자가 중단할 경우, 반쯤 수정된 코드가 작업 디렉토리에 남아 이전 상태로 되돌리기 어려움.
* **구현 방안**:
  - **옵션 A (Worktree 격리)**: 작업 시작 시 `.dev-flow/worktrees/{task_id}`를 생성하여 격리 실행. 완료 시 merge, 실패 시 worktree 삭제.
  - **옵션 B (Checkpoint Stash)**: 작업 시작 전 자동으로 `dev-flow-checkpoint-{timestamp}` Git Stash/스냅샷 커밋을 생성하고, 중단/실패 시 `[작업 롤백(Revert)]` 버튼을 제공하여 깨끗한 상태 복원.
* **영향 파일**:
  - [internal/git/git.go](internal/git/git.go)
  - [mainmodel.go](mainmodel.go)

---

### [P2] 비용 절감 및 런타임 안정성 최적화

#### 과제 P2-1: 로컬 사전 검증 게이트 (Pre-flight Verification Gate)
* **목표**: 비싼 Verifier LLM 호출 전, 로컬 툴체인으로 문법/정적분석/테스트를 초고속(수 초 내, 비용 0원)으로 1차 검증.
* **구현 방안**:
  1. `.dev-flow/config.json`에 `preVerify` 설정 스키마 추가:
     ```json
     {
       "preVerify": {
         "enabled": true,
         "stopOnFirstFailure": true,
         "timeoutSeconds": 60,
         "commands": [
           "git diff --name-only --diff-filter=ACMR | grep '\\.php$' | xargs -r -n1 php -l",
           "./vendor/bin/phpstan analyse --error-format=raw --no-progress",
           "./vendor/bin/pest --bail"
         ]
       }
     }
     ```
  2. Phase 2 (Builder) 완료 직후 `preVerify.commands` 순차 실행.
  3. 로컬 검증 실패 시, CLI 에러 출력을 그대로 피드백 헤더(`[로컬 사전 검증 실패 피드백]`)로 구성하여 Builder 즉시 재시도 (Verifier LLM 호출 생략).
* **효과**: PHP, Go, Node 등 전 언어 환경에서 단순 문법 에러로 인한 LLM API 비용 낭비 80% 이상 절감.
* **영향 파일**:
  - [internal/config/config.go](internal/config/config.go)
  - [internal/workflow/workflow.go](internal/workflow/workflow.go)
  - [mainmodel.go](mainmodel.go)

#### 과제 P2-2: 무응답(Stall) 감지 및 단계별 동적 타임아웃
* **목표**: AI CLI의 대화형 프롬프트 대기(Hang), 네트워크 지연, 무한 루프로 인한 파이프라인 정지 방지.
* **구현 방안**:
  1. 각 단계별 최대 실행 제한시간 설정(`TimeoutConfig`).
  2. 에이전트 실행 중 stdout/stderr 무출력 시간(Heartbeat) 추적 (예: 180초 무반응 시 Stall 이벤트 발행).
  3. Stall 감지 시 프로세스 그룹에 SIGTERM 전송 후 TUI에 `[계속 대기] / [강제 종료 후 재시도]` 선택 팝업 표시.
* **영향 파일**:
  - [internal/agent/agent.go](internal/agent/agent.go)
  - [internal/model/progress.go](internal/model/progress.go)
  - [mainmodel.go](mainmodel.go)

---

## 3. 구현 단계 및 마일스톤

| 단계 | 과제 | 목표 산출물 | 완료 기준 |
|---|---|---|---|
| **Phase 1** | P0-1, P0-2 | `adapter.go`, `agent.go` 리팩터링 | 파이프 없이 직접 실행, 에이전트 실패 시 정확한 exit code 수신, 128KB 초과 프롬프트 통과 |
| **Phase 2** | P1-1, P1-2 | `agent.go`, `git.go` 수정 | 한글 작업 기획서 파일명/커밋 정상 생성, 작업 중단 시 작업 트리 원복 테스트 통과 |
| **Phase 3** | P2-1, P2-2 | `preVerify` 및 타임아웃 엔진 구현 | PHP 프로젝트에서 `php -l`/`phpstan` 에러 시 LLM 호출 없이 Builder 재시도 확인 |

---

## 4. 검증 방안
1. **단위 테스트**: `go test ./internal/agent ./internal/git ./internal/workflow` 신규 테스트 추가.
2. **더미 에이전트 통합 테스트**: 의도적으로 문법 에러 코드를 작성하는 모의 빌더를 통해 `preVerify` 및 에러 피드백 루프 검증.
3. **대규모 프롬프트 부하 테스트**: 200KB 이상 텍스트 주입 시 프로세스 정상 스폰 여부 확인.
