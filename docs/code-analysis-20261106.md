# dev-flow 코드 분석 보고서 (2026-11-06)

> 근거: `main` 브랜치, 기획서 `AI_PLAN_20261106_Stage1` 실행 중 수집.
> 목적: `dev-flow-update-brief.md`의 분석 요약과 실제 코드의 차이, 미사용 코드, 발견된 잠재 위험을 기록한다.
> 본 문서는 기록만 하고 수정하지 않는다(수정은 Stage2~5 기획서 범위).

## 1. 미사용 코드 (제거 대상 — Stage3 T6)

### 1.1 `internal/agent/claude_pty.go` 전체 (183줄)

- `ClaudeAgent` 구조체와 `StartAgent`, `captureOutput`, `SendCommand`, `SendEOF`, `IsAlive`, `Shutdown`, `ForceKill` 메서드.
- **증거**: `grep -rn "ClaudeAgent\|StartAgent" --include="*.go" .` 결과가 정의부(claude_pty.go 내부)만 반환, 호출처 없음.
- 판단: 초기 PTY 대화형 실험 흔적로 추정. 현재 실행 경로는 `RunAgent`/`runAgentWithPty`(agent.go)로 통일됨.
- 제거 시 주의: `claude_pty.go`만 삭제하면 되고 다른 파일 수정 불필요(컴파일 의존 없음 확인 완료).

### 1.2 `internal/config/session.go:93` `GeneratePlanFilename`

- **증거**: `grep config.GeneratePlanFilename` 참조 0건. 실제 사용은 `agent.GeneratePlanFilename`(mainmodel.go:308 호출).
- 두 함수는 해시 계산 방식도 다름: agent판은 `sha256(requirement)` 고정(멱등), config판은 `sha256(baseName+now)` (호출 시점마다 변동).
- 판단: config판은 구버전 잔재. Stage3에서 제거.

## 2. 브리프 요약 대비 실제 코드 확인 결과

| 브리프 기술 | 실제 확인 | 판정 |
|---|---|---|
| mainmodel.go 약 748줄, 전체 제어 담당 | 748줄 정확 | 일치 |
| internal/agent 직접 실행+PTY 실행 지원 | `RunAgent`(exec, agent.go:255) / `runAgentWithPty`(agent.go:193) | 일치 |
| Architect=`claude --print`, Builder=`opencode run`(PTY), Verifier=`claude --print` | mainmodel.go:694-713 + dev-flow.config.json | 일치 |
| Verifier 실패 시 Builder 재시도, Builder 크래시 시 Architect 재시도 | mainmodel.go:517-531, 536-549 | 일치하나 **제3의 경로 누락**: Verifier 크래시(exit≠0)도 Builder 재시도함(mainmodel.go:551-564) |
| `.dev-flow-state.json` 단계별 저장/복구 | 정확. 단, **Builder 단계 진입 시에는 저장하지 않음**(아래 3.4) | 대체로 일치 |
| `git add .` 후 커밋/Push | mainmodel.go:718 | 일치 |
| 설정 3계층 병합 | config.go:97-127, 152-189 (PartialConfig 포인터 병합) | 일치 — 병합 규칙은 config_test.go로 고정 완료 |
| `go build ./...` 통과, 일부 패키지만 테스트 | 재확인 통과 (agent, rag만) | 일치 |

브리프의 요약은 실제 코드와 높은 정확도로 일치한다. 본 Stage1 실행으로 테스트 34개(mainmodel 9 + config 14 + agent 11 = 기존 3 유지 + 신규 8, 신규 합계 31개)가 현재 동작을 고정한다.

## 3. 발견된 임계 위험 목록 (기록만, 수정은 Stage2~5)

### 3.1 [High] `git add .` 전체 스테이징 — mainmodel.go:718
사용자가 의도하지 않은 파일(.env, 산출물, 임시 파일)이 커밋에 포함될 수 있다. 현재 저장소에도 미추적 파일 다수(`seo-analysis/`, `.omo/`, 스크린샷 등)가 존재해 실제 커밋 오염 가능성이 있다.
→ **Stage2 T1/T5**에서 명시적 스테이징 흐름으로 교체.

### 3.2 [Medium] 재시도마다 Requirement 무한 누적 — mainmodel.go:522, 541, 556
검증 실패/크래시마다 출력 전체를 Requirement에 append. 재시도 N회 시 프롬프트 길이가 실행 출력에 비례해 증가한다(T5 테스트로 동작 고정됨).
→ **Stage4 T3**에서 직전 실행 피드백만 첨부하도록 변경(전체 이력은 실행 로그 파일로 보존).

### 3.3 [Medium] `KillActiveProcess` 직접 자식만 종료 — agent.go:31-39
`process.Kill()`은 SIGKILL을 단일 프로세스에만 보낸다. `sh -c` 경로(Architect/Verifier)의 손자 프로세스(claude)와 PTY 경로의 자식들이 잔존할 수 있다. 또한 즉시 SIGKILL이라 정상 종료 처리(tee flush 등) 기회가 없다.
→ **Stage2 T6**에서 프로세스 그룹 종료(Setpgid + SIGTERM→SIGKILL)로 교체.

### 3.4 [Medium] 세션 복구 시 확인 없는 즉시 재실행 — mainmodel.go:80-91
재시작하면 저장된 단계의 에이전트가 사용자 확인 없이 재실행된다. Builder 진입 시점에는 세션을 저장하지 않으므로 복구 지점은 직전 저장값이다: 최초 Builder 진입이면 `hitl`(재시작 시 HITL 승인 단계로 복귀 — 재승인 필요, 중복 실행 없음), Verifier 재시도로 재진입한 경우면 `verifier`(재시작 시 Verifier 즉시 재실행). Builder 크래시 재시도로 Architect가 재실행되는 동안 재시작해도 저장값은 갱신되지 않으므로(제출 시점에만 `architect` 저장) 직전 저장값 기준으로 복구된다.
→ **Stage2 T6**(재개 확인 절차), **Stage4**(완료 단계 vs 실행 중 구분)에서 개선.

### 3.5 [Low] Verifier 판정이 부분 문자열 포함 여부뿐 — mainmodel.go:495-501
출력 어느 줄에든 `VERIFICATION_PASSED`가 있으면 통과. 오답 논의 중 우연히 문자열이 포함되면 오판한다.
→ **Stage5 T2/T3**에서 JSON 판정 우선+문자열 폴백으로 교체.

### 3.6 [Low] push 전 브랜치/remote/upstream 미검증 — mainmodel.go:732-742
`git push origin HEAD`를 사전 검증 없이 실행. remote 미설정 시 에러 로그만 남고 종료.
→ **Stage2 T1/T5**(ValidatePushReadiness)에서 개선.

### 3.7 [Info] 기타 관찰
- `beeep.Notify` 반환 에러 무시(headless 테스트에서 알림 실패해도 진행) — 의도된 완화 동작으로 판단, 테스트가 이를 활용함.
- 3개 재시도 경로가 **단일 RetryCount를 공유** — 한 파이프라인에서 서로 다른 유형의 실패가 합산되어 상한에 도달한다(문서화됨: docs/pipeline-behavior.md §3). Stage4에서 단계별 정책으로 분리 예정.
- `stripHarmfulAnsi` 블랙리스트에 없는 시퀀스(예: `\x1b[38;5;200m`)는 통과 — 블랙리스트 방식의 알려진 특성(테스트 TestStripHarmfulAnsi로 고정).
- 직접 실행 경로에서 stderr 라인 수집 시 **빈 라인도 errorLines에 append됨**(agent.go:344-346) — ErrorLog에 빈 줄이 포함될 수 있음(무해).

## 4. 후속 기획서 매핑

| 위험 | 기획서 |
|---|---|
| 3.1, 3.6 | AI_PLAN_20261106_Stage2_Git_And_Process_Safety (T1, T5) |
| 3.3 | AI_PLAN_20261106_Stage2_Git_And_Process_Safety (T6) |
| 3.4 | AI_PLAN_20261106_Stage2_Git_And_Process_Safety (T6) + Stage4 |
| 1.1, 1.2 미사용 코드 | AI_PLAN_20261106_Stage3_Responsibility_Separation (T6) |
| 3.2, RetryCount 공유 | AI_PLAN_20261106_Stage4_Task_Step_Execution_Model (T3) |
| 3.5 | AI_PLAN_20261106_Stage5_Structured_Architect_Verifier_IO (T2, T3) |

## 5. Stage1 실행 중 판정 기록

- T2 작성 중 테스트 가정 오류 1건: 기본 `GitAutoPush`가 `false`(config.go:55)인데 테스트가 `true`를 기대했음 → 현재 동작 고정이 목적이므로 **테스트를 수정**함(프로덕션 코드 불변).
- 모든 신규 테스트는 현재 동작 기준 GREEN 관측(기획서 constraints "동작 변경 금지" 준수). 실패로 관측된 실제 버그는 없음.
