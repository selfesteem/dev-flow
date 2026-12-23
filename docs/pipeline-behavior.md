# dev-flow 파이프라인 실제 동작 문서

> 작성일: 2026-11-06 · 최종 갱신: 2026-11-23 (PLAN-20261123-CORE-IMPROVEMENTS P0~P2 반영) · 근거: `main` 브랜치 실제 소스 코드
> 코드가 변경되면 이 문서를 함께 갱신할 것.
>
> **근거 표기 주의**: `mainmodel.go`의 라인 번호는 리팩터링 및 기능 추가로 변경될 수 있으므로, 함수명(`handleButtonAction`, `enterPendingDecision`, `runCommitExecute`, `startPreVerify`, `handleRollbackChoice` 등)과 `internal/workflow` 판정 메서드(`OnVerifierDone`, `OnBuilderCrash`, `OnArchitectPlanInvalid`, `OnPreVerifyFailed`)를 기준으로 탐색할 것.

## 1. 상태 전이 다이어그램

`internal/model/state.go`의 `Stage` enum 및 실제 런타임 분기 기준:

```
ConfigWizard ──(WizardDoneMsg)──▶ Idle
                                    │
                        (Enter: 요구사항 제출)
                                    ▼
                                Architect ◀──┐ exit 0 + 스키마 검증 실패
                                    │        │ (ValidatePlan, 원문 .raw.txt 보존)
                                    ├────────┘ 재시도 / 예산 소진 시 HITL(PlanInvalid)
                                    │
                                    ├─ exit ≠ 0 (크래시, 스폰실패 제외)
                                    │  └─▶ [다시 시도] / [중단] (pendingDecision="crash:architect")
                                    │
                                    │ exit 0 + 스키마 통과
                                    ▼
                                   HITL
                     ┌──────────────┼───────────────┐
          [실행/승인] │   [기획수정]  │   [작업중단]   │
                     ▼              ▼               ▼
           (Checkpoint 생성)       Idle        (체크포인트 존재?)
                     │                              ├─ 있음: [작업 롤백] / [변경 유지]
                     ▼                              └─ 없음: Idle
                  Builder ◀─────────────────────────┐
                     │                              │
         ┌───────────┴──────────┐                   │
   exit 0│                      │ exit ≠ 0          │
         ▼                      ├─ 기획서 존재+승인 ─┤ (재시도)
   (로컬 사전 검증)             └─ 그 외 ───────────┼─▶ Architect
         ├─ 미설정/비활성 ──────────┐                │
         ├─ 실패: 즉시 재시도 ─────┼────────────────┘ (AttemptKindPreVerify, Verifier 생략)
         └─ 통과 ──────────────────┤
                                   ▼
                                Verifier
                                   │
                     ┌─────────────┴────────────┐
                     │                          │
                  exit 0                      exit ≠ 0
                  +passed                     (크래시)
                  (ParseVerdict)                │
                     │                          └──▶ Builder (재시도)
                     │
                     │  exit 0, passed=false ──────▶ Builder (재시도)
                     ├─ gitAutoCommit=false ────────────────────────▶ Idle
                     ▼
(재시도 예산 소진 시 — Architect 스키마 실패 제외)
  현재 단계 유지 + [다시 시도] / [중단] 버튼 (pendingDecision="retry:{단계}")
  (정책 거부 유형 ConfigError/UserCancel은 버튼 없이 즉시 중단 → Idle)
     ▼
  CommitReview ──▶ ConfirmCommit  (alt+d로 커밋 대상 diff 보기, [메시지 수정] 가능)
                     ┌────────────┼──────────────┐
          [커밋 진행] │  [메시지 수정]             │ [커밋 생략]
                     ▼    (편집 후 복귀)           ▼
                Git 커밋                          Idle
                     ├─ gitAutoPush=true  ─▶ Push ─▶ Idle
                     └─ gitAutoPush=false ─▶ ConfirmPush ─▶ Idle
                                             ([Push]/[Skip])

(런타임 비동기 감시 — 무응답 Stall / 단계 제한시간 Timeout)
  무응답 지속 (stallSeconds 초과) ──▶ [계속 대기] (기준시각 갱신) / [강제 종료 후 재시도] (kill 후 재시도)
  단계 제한시간 (stages 초과)    ──▶ 프로세스 그룹 자동 강제 종료 후 FailureTimeout 재시도

(재시작 시 이전 세션 존재)
  Idle ──[이어서 진행]──▶ 저장된 단계 (PhaseStartMsg, 새 실행)
       ──[초기화하고 새로 시작]──▶ Idle (세션 폐기)
```

- `StageConfirmCommit`는 커밋 전 변경 파일 검토 단계(`state.go`, `CONFIRM_COMMIT`).
- `StageConfirmPush`는 커밋 후 push 여부 확인 단계(`state.go`, `CONFIRM_PUSH`).
- `ConfigWizard`는 로컬 설정 파일이 없을 때 최초 1회 진입.

## 2. 전이 트리거별 표

| 트리거 (tea.Msg) | 조건 | 현재 Stage → 다음 Stage | 구현 위치 |
|---|---|---|---|
| `tea.KeyEnter` (입력값 제출) | Idle + 입력값 비어있지 않음 | Idle → Architect | `mainmodel.go` (`PhaseStartMsg{StageArchitect}` 발행) |
| `PhaseStartMsg{Phase}` | 각 Phase 시작 | → Architect/HITL/Builder/Verifier/ConfirmPush | `mainmodel.go` |
| `AgentDoneMsg{ExitCode:0, Agent:"claude"}` | Architect 정상 종료 + `ValidatePlan` 통과 | Architect → HITL (title/summary 미리보기) | `OnArchitectDone` |
| `AgentDoneMsg{ExitCode:0, Agent:"claude"}` | `ValidatePlan` 실패 (원문 `{파일명}.raw.txt` 보존) | Architect → Architect (재시도) / 예산 소진 시 HITL(`PlanInvalid`, [기획수정] 포커스) | `OnArchitectPlanInvalid` |
| `AgentDoneMsg{ExitCode≠0, Agent:"claude"}` | Architect 크래시 (사용량 초과/스폰실패 제외) | Architect 유지 + [다시 시도]/[중단] 버튼 (`pendingDecision="crash:architect"`) | `OnArchitectCrash`, `enterPendingDecision` |
| `layout.ButtonClickMsg{Kind: ButtonApprove}` / `tea.KeyEnter` | HITL 승인 선택 | HITL → (Checkpoint 생성) → Builder | `handleButtonAction`, `ensureCheckpoint` |
| 버튼 [기획수정] | HITL | HITL → Idle (입력창으로 복귀, TEMP 기획서 보존) | `handleButtonAction` |
| 버튼 [작업중단] | HITL 또는 실행 중 | 작업 중단 분기: 체크포인트 존재 시 롤백 확인 / 없으면 Idle | `offerRollback` / `abortPipeline` |
| 버튼 [작업 롤백] | `PendingDecision="rollback"` | Git 인덱스·워킹 트리 복원 → Idle | `handleRollbackChoice` (`git.RollbackCheckpoint`) |
| 버튼 [변경 유지] | `PendingDecision="rollback"` | 변경 유지한 채 중단 → Idle (ctrl+c면 앱 종료) | `handleRollbackChoice` (`git.DropCheckpoint`) |
| `AgentDoneMsg{ExitCode:0, Agent:"opencode"}` | Builder 정상 종료 + `preVerify` 미설정/비활성 | Builder → Verifier | `mainmodel.go` `enterVerifierPhase` |
| `AgentDoneMsg{ExitCode:0, Agent:"opencode"}` | Builder 정상 종료 + `preVerify.enabled: true` | Builder 유지 (`preVerifying` 하위 상태) → 사전 검증 실행 | `startPreVerify` (`agent.RunPreVerify`) |
| `model.PreVerifyDoneMsg` | 사전 검증 모든 명령 성공 (exit 0) | Builder → Verifier (`preverify_passed` 이벤트) | `mainmodel.go` |
| `model.PreVerifyDoneMsg` | 사전 검증 명령 실패 / 타임아웃 | Builder → Builder (재시도, Verifier LLM 생략, 피드백 첨부) | `OnPreVerifyFailed`, `preVerifyFeedback` |
| 버튼 [계속 대기] | 무응답(Stall) 감지 팝업 노출 중 | 프로세스 유지, 무응답 기준 시각 리셋 | `handleStallWait` |
| 버튼 [강제 종료 후 재시도] | 무응답(Stall) 감지 팝업 노출 중 | 프로세스 그룹 종료 후 해당 단계 재시도 | `handleStallKill` |
| 단계별 제한시간 초과 (`timeouts.stages`) | 실행 시간 초과 감지 | 프로세스 그룹 종료 후 `FailureTimeout`으로 해당 단계 자동 재시도 | `handleAgentTimeout` |
| `AgentDoneMsg{ExitCode:0, Agent:"verifier"}` | `ParseVerdict` → passed=true | Verifier → 커밋 검토 (또는 gitAutoCommit=false면 Idle), 백그라운드 Curator 실행 | `OnVerifierDone` (`runCommitReview` 호출) |
| `AgentDoneMsg{ExitCode:0, Agent:"verifier"}` | `ParseVerdict` → passed=false | Verifier → Builder (재시도) | `OnVerifierDone` |
| `AgentDoneMsg{ExitCode≠0, Agent:"opencode"}` | Builder 크래시 | 기획서 존재 + HITL 승인 기록 시 Builder, 아니면 Architect (재시도) | `OnBuilderCrash` |
| `AgentDoneMsg{ExitCode≠0, Agent:"verifier"}` | Verifier 크래시 | Verifier → Builder (재시도) | `OnVerifierDone` |
| 재시도 예산 소진 (Verifier 실패/크래시, Builder 크래시, PreVerify 실패) | `Decision.Abort && !PolicyRejected` | 현재 단계 유지 + [다시 시도]/[중단] 버튼 | `enterPendingDecision` |
| 버튼 [다시 시도] | `PendingDecision != ""` | → `retry:{단계}`의 단계 (예산 `MaxRetries`만큼 연장, RetryCount 유지) | `handleButtonAction` |
| 버튼 [중단] (재시도 대기) | `PendingDecision != ""` | → 롤백 제안 또는 세션 폐기 후 Idle (기획서 보존) | `offerRollback` / `abortPipeline(true)` |
| 정책 거부 (ConfigError: 실행 파일 없음·스폰 실패 등) | `Decision.PolicyRejected` | → Idle 즉시 중단 (예산 미소진, 기획서 보존) | `abortPipelineFatal` |
| `CommitReviewMsg` | 커밋 검토 데이터 도착 | (어느 단계든) → ConfirmCommit + [커밋 진행]/[메시지 수정]/[커밋 생략] 버튼 + `--stat` 요약 | `mainmodel.go` |
| 버튼 [메시지 수정] / `alt+d` | ConfirmCommit | 다중 줄 메시지 편집 / 커밋 대상 diff 토글(늦은 `CommitDiffMsg`는 시퀀스로 폐기) | `mainmodel_commit.go` |
| `CommitDiffMsg` | diff 계산 완료 | 현재 시퀀스·단계·화면 상태가 맞을 때만 diff 표시, 아니면 폐기 | `mainmodel.go` |
| 버튼 [커밋 진행] / `CommitConfirmedMsg` | ConfirmCommit | ConfirmCommit → (스테이징+커밋 실행) → Git 커밋 결과 대기 | `runCommitExecute` |
| 버튼 [커밋 생략] / `CommitSkippedMsg` | ConfirmCommit | ConfirmCommit → Idle (상태 초기화) | `mainmodel.go` |
| `GitCommitDoneMsg{Success}` | 커밋 성공 | → Push 자동 또는 ConfirmPush | `mainmodel.go` |
| `GitPushDoneMsg` / `PushSkippedMsg` | push 완료/건너뜀/사전검증 실패 | → Idle (상태 초기화) | `mainmodel.go` |
| 버튼 [이어서 진행] / `SessionResumeMsg` | Idle + 재개 버튼 표시 중 | Idle → 저장된 단계 (PhaseStartMsg, **새 실행**) | `mainmodel.go` |
| 버튼 [초기화하고 새로 시작] / `SessionDiscardMsg` | Idle + 재개 버튼 표시 중 | Idle → Idle (세션 폐기 + 완전 초기화) | `mainmodel.go` |
| `WizardDoneMsg` | 위자드 설정 저장 | ConfigWizard → Idle | `mainmodel.go` |

## 3. 재시도 경로 및 정책

판정은 `internal/workflow.Engine`이 담당한다(`workflow.go`의 `On*` 메서드, 정책은 `retry.go`). 재시도 카운터는 `Engine.RetryCount`, 상한은 `Engine.MaxRetries`(초기값 = 설정 `maxRetries`, 기본 3). 모든 재시도 경로는 단일 `RetryCount` 예산을 공유한다.

| # | 경로 | 트리거 | 피드백 헤더 / 내용 | 판정 |
|---|---|---|---|---|
| 1 | 기획서 스키마 실패 → Architect 재시도 | claude exit 0 + `ValidatePlan` 실패 | `[기획서 스키마 오류 - 재시도 %d/%d]:` + 검증 오류 사유 | `OnArchitectPlanInvalid` |
| 2 | Verifier 검증 실패 → Builder 재시도 | verifier exit 0 + `ParseVerdict` passed=false | `[검증 버그 리포트 - 재시도 %d/%d]:` + 구조화 항목(이슈/수정요청/근거) | `OnVerifierDone` |
| 3 | Builder 크래시 → Builder 또는 Architect 재시도 | opencode exit ≠ 0 | `[빌드 에러 로그 피드백]:` + stderr | `OnBuilderCrash` |
| 4 | Verifier 크래시 → Builder 재시도 | verifier exit ≠ 0 | `[검증 실패 피드백]:` + stderr | `OnVerifierDone` |
| 5 | 로컬 사전 검증 실패 → Builder 재시도 (P2-1) | `preVerify` 명령 실패 / 타임아웃 | `[로컬 사전 검증 실패 피드백]:` + 실패 명령·exit·출력 꼬리 (`maxFeedbackBytes`) | `OnPreVerifyFailed` |
| 6 | 단계 제한시간 초과 → 단계 재시도 (P2-2) | `timeouts.stages` 초과 | `FailureTimeout` 분류, 같은 단계 재실행 | `handleAgentTimeout` |
| 7 | 무응답 Stall 강제 종료 → 단계 재시도 (P2-2) | Stall 팝업에서 [강제 종료 후 재시도] | 프로세스 kill 후 `FailureTimeout`으로 같은 단계 재실행 | `handleStallKill` |

공통 동작:
- **실패 분류** (`Classify`): exit 0 + 미통과 = `VerificationFailed`, 에러 로그에 `executable file not found`/`failed to start command` 등이 있으면 `ConfigError`, 시간 초과는 `FailureTimeout`, 그 외 exit≠0 = `ProcessCrash`. `ConfigError`/`UserCancel`은 **재시도 불가** — 예산을 소진하지 않고 즉시 중단(`abortPipelineFatal`, 기획서 보존).
- **예산 관리**: 재시도마다 `RetryCount++` 후 `RetryCount <= MaxRetries`면 다음 단계 `PhaseStartMsg` 발행.
- **예산 소진 시** (경로 2~5): 자동 중단하지 않고 `PendingDecision = "retry:{builder|architect}"`를 세션에 저장한 뒤 `[다시 시도]`/`[중단]` 버튼을 표시하고 데스크톱 알림을 보낸다(`enterPendingDecision`). 재시작 후에도 선택 UI가 복구된다. [다시 시도]는 `MaxRetries += 설정 maxRetries`(RetryCount는 유지), [중단]은 세션 폐기 후 Idle(기획서 보존, 체크포인트 있으면 롤백 선택 제공).
- **예산 소진 시** (경로 1): 중단 대신 HITL로 진입(`PlanInvalid`)하고 기본 포커스를 `[기획수정]`에 둔다.
- **피드백 구성**: `Requirement = BaseRequirement + 직전 피드백`으로 재구성된다(`rebuildRequirement`). 두 번째 재시도부터는 직전을 제외한 이전 시도들의 이슈가 `[이전 시도 요약]` 섹션으로 피드백 앞에 추가된다 (`internal/workflow/attempt_history.go`).
- **Builder 크래시 조건부 재시도**: 기획서 파일이 존재하고 HITL 승인 기록(`Step.Approved`)이 있으면 Builder만 재시도, 아니면 Architect부터 재시도.
- **동일 실패 감지**: 에러 마지막 10줄의 지문(`FailureFingerprint`)이 연속 `IdenticalFailureThreshold`(기본 2)회 같으면 "조기 중단을 검토하세요" 경고 표시.
- **사용량 한도 감지 (`DetectUsageLimit`)**: 에러 로그나 출력에서 rate/usage limit 감지 시 자동 재시도하지 않고 `pendingDecision: "usage:{stage}"`로 일시 정지하여 사용자 선택 유도.

## 4. 기획서 파일 수명주기

1. **생성**: 요구사항 제출 시 `agent.GeneratePlanFilename(requirement)`로 결정 — `plans/AI_PLAN_{YYYYMMDD}_{sha256(requirement)[:7]}_TEMP.json` (`agent.go`). 동일 요구사항은 항상 동일 파일명(멱등).
2. **기록 (P0-1)**: 설정 args의 `| tee {filename}` 래핑은 `GenericAdapter`에 의해 추출되어 `CommandSpec.OutputFile`로 전환된다. Go 엔진이 직접 stdout 원문을 해당 경로에 기록하므로 쉘 파이프로 인한 exit code 은폐가 원천 차단된다.
3. **리네임 (P1-1)**: Verifier 통과 시 `SummarizePlanFilename`이 제목을 추출하여 최종 파일명으로 `os.Rename`한다.
   - Suffix 결정 순서: ① 기획서 JSON의 영문 `slug` 필드 우선 → ② 순수 ASCII `title` → ③ TEMP 해시 → ④ `plan`.
   - 충돌 방지: 같은 이름이 이미 존재하면 `_2`, `_3`… 접미사를 부여한다 (`agent.UniquePlanPath`).
   - 한글 제목 처리: 비ASCII 문자열이 포함된 한글 제목도 기획서 내 영문 slug 또는 고유 해시를 통해 식별 가능한 파일명으로 생성된다.
4. **소비**: Builder는 `-f {filename}`로 기획서를 읽고, Verifier 프롬프트에 기획서 경로가 전달된다.
5. **Git 커밋 메시지 (P1-1)**: 파일명이 아닌 기획서 JSON의 `title` 필드를 직접 참조하여 `feat: {title}` 형태로 커밋 메시지를 생성한다 (`workflow.CommitMessage`).

## 5. 세션 저장과 복구

저장 파일: `.dev-flow/state.json` (구 `.dev-flow-state.json`은 시작 시 자동 이동).
저장소 구현은 `internal/session`(`Repository` 인터페이스, `NewJSONFileRepository`).

스키마(v2):
- 기본 필드: `stage`, `requirement`, `filename`, `retryCount`, `sessionId`, `updatedAt`, `lastPid`, `lastAgent`
- 이력 필드: `tasks`, `steps`, `executions`
- 재시도/보류 필드: `pendingDecision`, `maxRetries`, `baseRequirement`, `attemptHistory`
- PLAN 모드 필드: `mode`, `attachedPlan`
- 체크포인트 필드: `checkpoint` 스냅샷 메타데이터 (`Ref`, `Sha`, `IndexSha`)

주요 저장 시점:
- 요구사항 제출 직후 (`architect`, PID 대기)
- Architect 정상 종료 / HITL 진입 (`hitl`)
- HITL 승인 / Builder 진입 (`builder`, 승인 기록 포함, PID 대기)
- Verifier 시작 (`verifier`, PID 대기)
- 재시도 예산 소진 / 사용량 한도 / 체크포인트 롤백 대기 (`pendingDecision` 기록)

복구 동작:
- 세션 파일 존재 시 시작 시점에 자동으로 이어 실행하지 않고 Idle에서 `[이어서 진행]` / `[초기화하고 새로 시작]` 버튼 표시.
- Linux에서는 `/proc/{lastPid}/cmdline`을 통해 이전 프로세스 생존 여부를 검증하고 경고 표시.
- 재개 선택 시 저장된 단계가 **새 프로세스 실행**으로 시작됨.
- `pendingDecision`이 `"rollback"`인 경우 시작 시 롤백 선택 화면 복구.

## 6. Git 흐름

검증 통과 후 (`gitAutoCommit: true`):
1. **커밋 검토 (`StageConfirmCommit`)**: `git.StatusShort()`로 변경 파일 목록 수집 + `git.DetectSensitive()`로 민감 파일 감지.
   - 민감 파일(`.env`, `*.pem`, `*.key` 등) 경고 표시 및 커밋 대상에서 제외 예정 안내.
   - 런타임 산출물 자동 제외: `.dev-flow/` 하위 로그·세션 파일 및 `*.raw.txt`는 대상 프로젝트의 `.gitignore`와 무관하게 커밋 스테이징에서 자동 제외 (`IsRuntimeArtifact`). 기획서 파일(`plans/AI_PLAN_*.json`, `plans/PLAN_*.md`)은 정상 커밋 대상.
   - `--stat` 변경 요약 표시 (`git.DiffStat`/`FormatStat`, 실패 시 경고 한 줄).
   - `alt+d`로 HEAD 기준 전체 diff 보기 — 실제 커밋 대상만, 200KB 상한, index 불변, rename 원본 삭제분 포함. `Esc` 또는 `alt+d`로 원래 로그 복원.
   - `[메시지 수정]`으로 여러 줄 커밋 메시지 편집 — Enter 저장 / `alt+enter`·`ctrl+j` 줄바꿈 / Esc 취소. 수정 메시지는 세션에 저장하지 않고 커밋 실패 재시도에도 유지.
2. **커밋 실행 (`runCommitExecute`)**:
   - 인덱스 사전 검사: 사용자가 미리 `git add`한 변경 중 민감 파일이 있으면 커밋을 중단하고 수동 unstage 안내.
   - 비민감 변경 파일만 `git add -- <paths>`로 명시적 스테이징 (`git add .` 사용 안 함).
   - 커밋 메시지: `feat: {title}` (기획서 JSON의 `title` 필드 기준, P1-1).
3. **Push 연계 (`runGitPush`)**:
   - `gitAutoPush=true` 시 자동 push 실행.
   - `gitAutoPush=false` 시 `StageConfirmPush`에서 `[Push to remote]` / `[Skip]` 선택.
   - Push 전 origin 존재, detached HEAD 여부, upstream 추적 브랜치를 사전 검증.

### 작업 체크포인트 및 롤백 (P1-2, 옵션 B)
- **생성 시점**: `checkpoint.enabled: true`(기본)일 때 HITL 승인 후 Builder 첫 진입 전 `git.CreateCheckpoint`를 호출해 현재 Git 인덱스 및 워킹 트리 스냅샷을 생성.
- **롤백 제안**: Builder가 1회 이상 실행된 후 작업이 중단(HITL [작업중단], 재시도 소진 후 [중단], Ctrl+C 등)되면 `[작업 롤백]` / `[변경 유지]` 선택 화면 표시.
- **롤백 실행 (`git.RollbackCheckpoint`)**:
  - `git read-tree <IndexSha>`로 작업 시작 시점의 인덱스를 완벽하게 복원.
  - `.dev-flow` 디렉터리를 제외하고 워킹 트리의 변경·추가된 파일을 시작 시점으로 복원.
- **정리**: 정상 커밋 완료 또는 [변경 유지] 선택 시 체크포인트 Git ref 자동 삭제.

## 부록: 에이전트 실행 방식

- **쉘 파이프 제거 및 직접 실행 (P0-1)**: `GenericAdapter`가 설정의 `| tee {filename}`를 `CommandSpec.OutputFile`로 전환하여 Go 실행 엔진이 stdout을 파일에 직접 기록한다. 이를 통해 에이전트 비정상 종료 시 exit code가 `tee`에 의해 0으로 왜곡되는 현상을 원천 방지한다. 남은 임의 파이프(`| jq` 등)는 `sh -c` + `set -o pipefail`로 실행된다.
- **프롬프트 전달 모드 (P0-2)**: `promptInput` 설정을 지원한다 (`"arg"` / `"stdin"` / `"file"`).
  - claude 계열 기본 에이전트는 `"stdin"` 모드로 동작해 Linux `MAX_ARG_STRLEN`(128KB) 한계를 회피한다.
  - `"arg"` 모드에서도 프롬프트가 32KB(`LargePromptThreshold`)를 초과하면 자동으로 임시 파일(`"file"`)로 전환된다.
  - `{prompt_file}` 매크로 사용 시 자동 파일 전환이 억제되며, `"stdin"` + `usePty: true` 조합은 생성 시점에 거부된다.
- **로컬 사전 검증 Gate (P2-1)**: `preVerify.enabled: true`일 때 Builder 완료 직후 설정된 쉘 명령들을 순차 실행한다 (`agent.RunPreVerify`). 실패 시 비싼 LLM(Verifier) 호출 없이 Builder 재시도로 즉시 전환된다.
- **무응답 Stall 감지 및 단계 타임아웃 (P2-2)**:
  - `timeouts.stallSeconds`: 마지막 출력 이후 일정 시간 무응답 시 `[계속 대기]` / `[강제 종료 후 재시도]` 선택 팝업 표시. 프로세스는 선택 전까지 계속 실행된다.
  - `timeouts.stages`: 단계별 최대 실행 제한시간 초과 시 확인 없이 프로세스 그룹을 자동 강제 종료하고 같은 단계를 재시도한다.
- **프로세스 그룹 단위 격리 및 종료**: Unix 환경에서 `setProcessGroup`을 통해 새 프로세스 그룹을 생성하며, 취소/종료 시 `killProcessGroup`(SIGTERM → 폴링 → SIGKILL)으로 손자 프로세스까지 확실하게 정리한다.
- **ANSI 필터링**: 직접 exec 경로는 `stripHarmfulAnsi`(블랙리스트 기반), PTY 경로는 `stripAllAnsi`를 거쳐 TUI 제어 시퀀스 충돌을 방지한다.
