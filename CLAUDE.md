# dev-flow

AI 기반 3단계 개발 자동화 TUI 파이프라인 CLI 도구.

## 실행

```bash
go run .             # 직접 실행
go build -o dev-flow && ./dev-flow  # 빌드 후 실행
go run . knowledge list  # 지식 관리 서브커맨드 (아래 "`dev-flow knowledge` 명령")
go run . version         # 빌드 버전 정보 (--check: 원격 최신 버전 즉시 확인)
go run . update --check  # 업데이트 확인만 (적용: dev-flow update [--yes] [--channel commit|release])
./install.sh          # 빌드 후 /usr/local/bin/dev-flow 설치 (--test: 테스트 선행, PREFIX=… 경로 변경, --uninstall 제거)
```

서브커맨드 종료 코드(version·update): 0=최신/성공, 10=업데이트 있음(--check), 1=오류, 2=사용법 오류.

## 이 저장소의 커밋 메시지

이 저장소에 커밋할 때 제목은 영어, 본문은 한국어로 쓴다. 자세한 규칙은 `AGENTS.md`의 "이 저장소의 커밋 메시지"를 따른다. dev-flow가 사용자 프로젝트에 만드는 커밋 메시지와는 별개다.

## 아키텍처

```
main.go              # 진입점, bubbletea 앱 초기화 (`dev-flow knowledge …`면 knowledgecli로, `version`/`update`면 updatecli로, `clean`이면 cleancli로 분기) + 시작 시 백그라운드 버전 확인·런타임 산출물 자동 정리
mainmodel.go         # MainModel 구조체, Init/Update/View (Elm Architecture, Msg 디스패치·UI 전용)
mainmodel_plan.go    # PLAN 모드 흐름(모드 전환·Planner 완료·기획서 저장/커밋)·기획서 첨부(alt+o)·이어서 구현
mainmodel_work.go    # 업무 폴더·다음 단계 이어가기 — 업무 생성·확정·단계 완료 기록(work.json)·`/next`·`alt+n`·`/works`·업무 picker(x 두 번 종료·d 두 번 수동 완료)·단계 완료 버튼·Idle 📌 표시·중단 업무 재개(보존 기획서로 HITL 재진입)
mainmodel_agents.go  # 역할별 CLI 선택(/agents·alt+a) 2단계 목록 — 프리셋 선택·로컬 저장·agent_cli_changed 이벤트
mainmodel_commit.go  # 커밋 검토 UI — --stat 요약·alt+d diff 토글(로그 백업/복원)·[메시지 수정] 편집·수정 메시지 보관
mainmodel_knowledge.go # 지식 저장소 열기·요구사항별 검색/재시도 추가 검색·첨부 기획서 항목 제외·적재·Curator 호출
mainmodel_help.go    # 단축키 안내 패널(alt+h) 내용 — 현재 단계·상태에서 동작하는 키 목록(helpEntries)
mainmodel_fallback.go # 에이전트 대체(fallbacks) 전환 — activeAgent·maybeAgentFallback·tryAgentFallback, 판정 주체(verified_by)
mainmodel_takeover.go # Builder 사용량 한도 시 Planner 에이전트로 이어받기 — takeoverOffer(버튼 표시 판정)·takeOverBuilder
mainmodel_resume.go  # 멈춘 단계부터 이어가기 — 세션 복원(restoreSession)·단계 재시작(resumeAt)·중단한 작업 보관(suspendSession)·시작 시 제안
mainmodel_opencodewatch.go # opencode 세션 실패 감시 — opencode 실행 중 15초마다 opencode.db 조회, 멈춘 한도·혼잡 실패면 프로세스 종료 후 fallbacks/usage 일시 정지 경로로 (설계 문서 31)
mainmodel_command.go # 입력창 슬래시 명령(/exit·/quit·/plan·/build·/attach·/kb·/version·/update·/agents·/next·/works·/help) — 입력 전체가 정확히 일치할 때만 처리
internal/
  ├── version/           # 빌드 버전 정보 (T1) — Commit/BuildDate/SourceDir/Repo, ldflags 주입, 없으면 buildinfo vcs.* 폴백
  ├── update/            # GitHub 최신 버전 확인·자체 업데이트 (T3~T7)
  │   ├── check.go       # GitRemoteChecker(git ls-remote, GIT_TERMINAL_PROMPT=0)·GitHubAPIChecker(releases/latest)·RunCheck·ResolveToken(GITHUB_TOKEN→GH_TOKEN→gh auth token)
  │   ├── cache.go       # 확인 결과 캐시 ~/.config/dev-flow/update-check.json (원자적 쓰기, Fresh 유효기간)
  │   ├── apply_source.go # commit 채널 적용 — sourceDir 검증(존재·git·origin 일치)·dirty/브랜치/ff 가능 검사·merge --ff-only·install.sh(PREFIX 추론)·설치 검증
  │   └── apply_release.go # release 채널 적용 — 에셋 다운로드(octet-stream+토큰)·SHA256 검증·단일 바이너리만 해제(경로 탈출 거부)·.old 백업 후 원자적 rename 교체·롤백
  ├── updatecli/         # `dev-flow version` / `dev-flow update` 서브커맨드 (T5, TUI 없음)
  ├── usage/             # 역할별 토큰 사용량 집계 + opencode 세션 실패 판정(opencode_watch.go — DetectStuckOpenCodeFailure) — claude(~/.claude/projects jsonl)·opencode(opencode.db — 1.x message·2.x session_message 테이블 자동 감지) 로컬 기록을 실행 시간 구간·cwd로 합산 (Collect/Report)
  ├── housekeeping/      # 런타임 산출물 정리 엔진 (T2~T4) — Plan(미리보기·적용 분리)·Apply·보호 집합·.last-cleanup
  │   ├── housekeeping.go # Plan/Apply — 실행 로그(쌍 단위·기간·개수·용량)·TEMP/raw·에러 로그 회전, git 추적 제외
  │   └── protect.go     # ProtectSet(세션 참조·currentLogFile 보호)·ProtectPathsFromSession
  ├── cleancli/          # `dev-flow clean` 서브커맨드 (T3, TUI 없음) — 미리보기 기본·--yes 삭제·--older-than·--all-logs·--force
  ├── agent/
  │   ├── agent.go         # 실행 엔진 (Execute/RunAgentContext, 파이프 드레인 후 Wait, ANSI 필터)
  │   ├── adapter.go       # AgentAdapter/GenericAdapter·CommandSpec·AgentResult
  │   ├── capture.go       # RunCapture — 전역 상태·PTY 없이 한 번 실행해 출력 전체 반환 (백그라운드 Curator용)
  │   ├── workdir.go       # 업무 폴더 — NewWorkDir(TEMP 생성)·FinalizeWorkDir(확정 리네임)·work.json 원자적 읽기/쓰기·ListWorks·TEMP 폴더 일괄 삭제 가능 판정
  │   ├── planfile.go      # JSON 기획서 최종 파일명 (SummarizePlanFilename·UniquePlanPath)·결과 파일 저장
  │   ├── claudestream.go  # Claude 실시간 출력 — 실행 옵션 추가·이벤트를 진행 줄과 최종 답으로 분리
  │   ├── linesink.go      # 실행 라인 싱크 — .dev-flow/logs/executions/{id}.log 보존 + 화면용 정제
  │   ├── plan_schema.go   # Architect 기획서 최소 스키마 검증 (ValidatePlan)
  │   ├── plandoc.go       # PLAN 모드 Markdown 기획서 — 정규화·최소 검증·미리보기·파일명(PLAN_*.md)·목록(ListPlanDocs)
  │   ├── preverify.go     # 로컬 사전 검증 RunPreVerify (sh 명령 순차 실행·타임아웃·프로세스 그룹 kill, P2-1)
  │   ├── verdict.go       # Verifier 구조화 판정 (ParseVerdict — JSON 우선·문자열 폴백)
  │   ├── process_unix.go  # 프로세스 그룹 종료 (Unix)
  │   └── process_windows.go # Windows no-op 폴백
  ├── workflow/            # 파이프라인 순수 도메인 (I/O·프로세스·TUI 의존 없음)
  │   ├── workflow.go      # Engine·Decision·전이표·피드백 생성
  │   ├── work.go          # 업무 모델(Work·WorkStage·WorkRef, work.json)·next_stages 느슨한 해석·단계 목록 고정·진행률·Architect `[진행 중 업무]` 섹션 (순수 함수)
  │   ├── mode.go          # Mode(build/plan)·AttachedPlan(첨부 기획서 스냅샷)·첨부 요구사항 문구
  │   ├── domain.go        # Task/Step/Execution 도메인 모델 (세션 v2 직렬화)
  │   ├── retry.go         # 재시도 정책 (FailureKind·조건부 Builder 재시도)
  │   ├── attempt_history.go # 재시도 이력 요약 ([이전 시도 요약] 섹션, AttemptSummary)
  │   ├── usage_limit.go   # 사용량 한도 감지 (DetectUsageLimit)·서버 혼잡 감지 (DetectCapacityError)·pendingDecision 파싱
  │   ├── fallback.go      # 에이전트 대체 전환 상태 (AgentFallback — 역할별 Sticky/Current 인덱스)
  │   ├── knowledge.go     # 작업 단위 지식 주입 상태 (KnowledgeState·KnowledgeRef, 제외 토글·실패 기록)
  │   ├── wizard.go        # 위자드 답변 파싱·커밋 메시지 생성
  │   └── prompts.go       # 에이전트 프롬프트 (requirement 파라미터화)
  ├── session/
  │   └── session.go       # 세션 저장소 (Repository, JSON 원자적 쓰기, v2 스키마)
  ├── events/
  │   ├── events.go        # 구조화 이벤트 JSONL 싱크 (.dev-flow/logs/events.jsonl)
  │   └── linesink.go      # 실행 로그 라인 싱크
  ├── git/
  │   ├── git.go           # status 파싱·민감 감지·명시적 스테이징·push 사전 검증
  │   ├── checkpoint.go    # 작업 시작 시점 스냅샷·인덱스 복원·선택적 롤백 (P1-2, 옵션 B)
  │   ├── commit.go        # 커밋 검토·실행 (민감 제외·staged 재검사·런타임 산출물 자동 제외)
  │   └── diff.go          # 커밋 대상 diff·--stat 계산 (HEAD 기준, index 불변, 200KB 상한)
  ├── config/
  │   ├── config.go        # 설정 로드 (3단계 병합: Default→Global→Local)·preVerify/timeouts 정규화
  │   ├── presets.go       # 역할별 CLI 프리셋 표(AgentPreset·MatchAgentPreset)·로컬 에이전트 저장(SetLocalAgent, agents.{역할}만 원자적 패치)
  │   └── session.go       # session.Repository 하위호환 래퍼 (Deprecated)
  ├── knowledge/           # 지식 주입 도메인
  │   ├── paths.go         # 프로젝트/공통 knowledge.db 경로
  │   ├── retrieve.go      # Stores(저장소 열기 OpenStores)·단계별 검색·임베딩 차단기
  │   ├── ingest.go        # 완료 작업 적재 (plan/result/failure_fix, 검색 텍스트·중복 판별 키)·backfill
  │   ├── format.go        # 프롬프트 지식 섹션(FormatSection)·HITL 목록·토글 키(1~9, a~z)
  │   ├── curator.go       # Curator 프롬프트·출력 파싱·후보 적재
  │   └── stack.go         # 루트 표지 파일로 스택 태그 감지 (DetectStack)
  ├── knowledgecli/
  │   ├── cli.go           # `dev-flow knowledge` 서브커맨드 (list/add/remove/backfill/reindex/extract/review)
  │   └── review.go        # 공통 지식 후보 검토 TUI (ReviewModel)
  ├── context/
  │   └── context.go       # Git/프로젝트 컨텍스트 수집
  ├── layout/
  │   ├── layout.go        # TUI 레이아웃 구성
  │   ├── picker.go        # 첨부 기획서 선택 목록 (↑/↓·Enter·Esc)
  │   ├── helppanel.go     # 로그 영역 오른쪽 단축키 안내 패널 (HelpEntry, 폭 34칸, 80칸 미만이면 숨김, 입력 패널은 전체 폭 유지)
  │   ├── logpanel.go      # 로그 뷰포트 (viewport)
  │   └── inputpanel.go    # 입력 폼·버튼 그룹 (HITL/커밋 검토/Push/세션복구/재시도)
  ├── model/
  │   ├── state.go         # Stage enum 및 상태 타입
  │   ├── progress.go      # 실행 중 경과·무출력 추적 + StallDue/Exceeded (시각 주입, P2-2)
  │   └── messages.go      # tea.Msg 타입 정의 (PreVerifyDoneMsg·사전 검증 결과 타입 포함)
  └── logger/
      └── logger.go        # 에러 로깅 (.dev-flow/logs/dev-flow-error.log)
rag/                   # 지식 저장소: SQLite(modernc, CGO 불필요)·FTS5 키워드 검색·OpenAI 호환 임베딩·하이브리드 점수
  ├── store.go           # 저장소 열기·스키마 이전(v1→v2)·CRUD·상태(pending/approved/…)
  ├── outcomes.go        # 작업별 검증 결과 기록·집계(쓰인 작업·통과·실패 없이 통과)
  ├── entry.go           # Entry 모델·SearchText
  ├── search.go          # 키워드 검색·불용어·점수 규칙
  ├── embed.go / cosine.go # OpenAI 호환 /embeddings 클라이언트·코사인 유사도
  └── hybrid.go          # 키워드+임베딩 하이브리드 점수
.dev-flow/             # dev-flow 런타임 루트 (사용자 프로젝트의 logs/·plans/와 충돌 방지)
  ├── plans/           # 기획서 파일 저장소 (사용자 프로젝트에서는 커밋 대상; 이 저장소의 자체 개발 기록물은 추적하지 않음). 새 업무는 업무 폴더, 기존 평면 파일(AI_PLAN_*.json, PLAN_*.md)은 그대로 읽힘
  │   ├── {YYYYMMDD}_{slug}/        # 업무 폴더 — work.json, PLAN.md(PLAN 시작·기획서 첨부 때만), stage{K}.json, stage{K}_RESULT.json
  │   └── {YYYYMMDD}_{hash7}_TEMP/  # 확정 전(1단계 Verifier 통과·PLAN 승인 전) 업무 폴더 — stage{K}_TEMP.json·PLAN_TEMP.md·*.raw.txt. 승인된 1단계 기획서가 남은 재개 가능 폴더는 '중단됨'으로 이어가기 목록에 나온다
  ├── logs/            # 로그 파일 저장소 (dev-flow-error.log, events.jsonl, executions/, curator/)
  ├── sessions/        # 중단한 작업의 멈춘 단계 ({업무 폴더명}.json, 커밋 제외)
  ├── mode             # 저장된 실행 모드 (`build`/`plan`, 없으면 BUILD, 커밋 제외)
  ├── state.json       # 세션 상태 (구 .dev-flow-state.json — 시작 시 자동 이동)
  ├── knowledge.db     # 프로젝트별 지식 저장소 (SQLite WAL, 커밋 제외). 공통 지식은 ~/.config/dev-flow/knowledge.db
  ├── rag.json         # 레거시(미사용) — 구 RAG 영속화. 커밋 제외 목록에만 남음
  └── config.json      # 프로젝트별 설정 오버라이드 (구 dev-flow.config.json — 시작 시 자동 이동)
```

## 파이프라인 흐름

1. **Phase 1 - Architect**: `claude --print --dangerously-skip-permissions "{prompt}" | tee {filename}` 실행 -> JSON 기획서 생성 -> `ValidatePlan` 최소 스키마 검증 (실패 시 원문 `.raw.txt` 보존 후 재시도)
   - **비정상 종료**(exit≠0, 사용량 한도 제외 — Planner 동일): 자동 재시도하지 않고 에러 꼬리 5줄·실행 로그 경로와 함께 `[다시 시도]` / `[중단]` 표시 (`pendingDecision: "crash:architect"`, 예산·Requirement 불변, 재시작 후에도 복구). 명령 미설치 같은 스폰 실패(구성 오류)는 원인을 보여주고 즉시 중단 (`workflow.Engine.OnArchitectCrash`)
   - **작업 범위 고정 문구** (`architectStageScopeRule`): 한 번의 구현을 tasks 3~4개·코드 약 1,000줄 이내로 제한하도록 지시한다. 조사·점검·문서 작업은 코드 줄 수로는 나뉘지 않으므로 읽을 분량(직접 판정할 대상 약 30개·자료 약 20만 자)으로 제한하고, 8단계를 넘으면 우선순위가 높은 대상부터 담고 빠진 범위를 summary에 밝히게 한다. 요구사항(또는 첨부 기획서)이 크면 독립 단계로 나눠 첫 단계(또는 요구사항이 지정한 단계)만 `tasks`에, 나머지는 `next_stages`에 적고 summary 끝에 `전체 N단계 중 K단계`를 밝힌다. Builder·Verifier 프롬프트는 `next_stages`를 구현·검증 범위에서 제외한다 (대형 작업 시 opencode GLM 컨텍스트가 압축 없이 누적되어 토큰이 급증하는 문제 대응). 다음 단계는 요구사항에 "2단계 구현"처럼 지정해 다시 제출
   - **업무 폴더·다음 단계 이어가기** (설계 문서 29): 새 요구사항은 `.dev-flow/plans/{YYYYMMDD}_{hash7}_TEMP/`를 만들고 단계 기획서를 `stage{K}_TEMP.json`으로 쓴다. **1단계 Verifier 통과 시** 폴더가 `{YYYYMMDD}_{slug}/`로 확정 리네임되고(기존 기획서 리네임과 같은 시점) 1단계 기획서의 `next_stages`가 `work.json`의 단계 목록으로 **고정**된다(없으면 1단계짜리 업무 — 이어가기 UI 없음). 이후 단계는 `[다음 단계 진행 (K/N)]` 버튼(단계 완료·커밋/push 뒤 남은 단계가 있을 때; `[나중에]`를 누르면 업무는 active로 유지, `[업무 완료 처리]`는 남은 단계를 `skipped`로 기록하고 업무를 done으로 마감)·Idle `/next`·`alt+n`·업무 `PLAN.md` 첨부(`alt+o`)로 시작한다. Requirement는 `{업무 제목} — {K}단계: {단계 제목}`(+입력창 내용은 `\n[추가 지시]: …`)이고, **2단계 이상일 때만** Architect 프롬프트에 `[진행 중 업무 — 전체 N단계 중 K단계를 구현하라. 단계 목록은 고정이며 다시 나누지 마라]` 섹션(원래 요구사항·단계 목록·이전 단계 요약, 단계당 1,500자)을 덧붙인다 — 1단계·단일 작업의 프롬프트는 기존과 바이트 단위로 동일. 이후 단계 기획서의 `next_stages`는 목록에 반영하지 않고 로그 한 줄만 남긴다. 단계마다 기존 HITL(`[실행/승인]`/`[기획수정]`/`[작업중단]`)을 그대로 거치며 전 단계 자동 연속 실행은 없다. 단계를 중단·롤백하면 그 단계 TEMP 파일만 지우고 단계는 pending으로 남는다(재시도 대기 중 중단 시 Architect crash·사용량 초과로 실패한 2단계 이상의 `stage{K}_TEMP.json`·`.raw.txt`도 같이 지운다 — 이어가기가 같은 경로에 다시 쓰므로). 외부에서 이미 다 끝낸 업무는 업무 선택 목록(`/works`·`/next`·`alt+n`의 picker)에서 `d` 두 번, 또는 단계 완료 버튼 `[업무 완료 처리]`로 완료 처리할 수 있다 — 남은 pending 단계를 `skipped`로 기록하고 work.json을 `done`으로 저장하며 `work_completed` 이벤트(`manual=true`·`skipped=N`)를 남긴다. **재시도 대기 중 중단된 1단계 업무(재개 가능)**: 사용량 초과·스톨·롤백 대기 등에서 `[중단]`·`[변경 유지]`·`[작업 롤백]`을 고르면(`abortPipeline`, preservePlan=true) 승인된 `stage1_TEMP.json`을 보존하고 work.json에 `interruptedAt`(RFC3339, omitempty — 레거시 폴더는 필드가 없어도 인식)을 기록한다. 이 폴더는 `agent.ResumableTempWork`(TEMP 이름 + work.json status=active + stage1_TEMP.json의 `ValidatePlan` 통과)로 재개 가능으로 판정되어 Idle 배너에 `📌 중단된 업무: {제목} (1단계 승인됨) — /works로 이어서 진행`(여럿이면 `(외 N건)`)이 나오고, 업무 picker에서는 active 목록 다음 `── 중단된 업무 ──` 구분선 아래 `{제목} (중단됨)`으로 나온다(현재 작업 대상 — `[기획수정]`·재시도 대기 중 — 은 제외). Enter를 고르면 멈춘 단계 기록(`.dev-flow/sessions/`)이 있으면 그 단계부터, 없으면(이전 버전에서 중단한 업무) Architect를 다시 실행하지 않고 보존 기획서로 HITL 승인 화면(`state.Filename=stage1_TEMP.json`, `wf.Work={Dir, Stage:1}`, Requirement=work.json requirement + 입력창 내용은 `[추가 지시]`, 지식 재검색, `🔁 중단된 업무 재개` 로그)부터 다시 시작한다 — 이후 `[실행/승인]`→Builder(새 체크포인트)→Verifier→확정 리네임은 기존 흐름 그대로다. `/next`·`alt+n`의 자동 시작 조건(active 1개·planned 0개)에는 재개 가능 업무를 넣지 않고 picker를 연다. 중단 업무에서 `d` 두 번(수동 완료)은 단계가 없어 동작하지 않고 안내 한 줄만 남기며, `x` 두 번은 work.json을 `abandoned`로 저장해 이후 housekeeping 대상으로 되돌린다. `[기획수정]` 후 다른 요구사항을 재제출하거나 다른 업무를 `/next`로 이어가면 버려진 이전 1단계 TEMP 폴더를 통째로 정리하고(첨부 복사본 `PLAN.md` 포함 — PLAN 승인본·확정 폴더·`work.json`은 유지), 확정 폴더에 남은 `stage{K}_TEMP.json`·`.raw.txt`만 지운다. 업무 상태: `planned`(PLAN 승인만 됨)→`active`→`done`(마지막 단계 통과 또는 수동 완료 — 남은 단계는 `skipped`)/`abandoned`. 단계 상태: `pending`→`done`/`skipped`(알 수 없는 값은 파서 오류 없이 그대로 로드된다). 폴더 생성 실패 시 경고 후 기존 평면 경로로 진행하고 오류는 에러 로그 `WORK` 카테고리에 남는다. 이벤트: `work_created`·`work_stage_completed`·`work_completed`·`work_abandoned`
   - **지식 주입**: 요구사항 제출 시 프로젝트 지식(plan/result 최대 3)과 공통 지식(rule/build_fix 최대 5)을 검색해 프롬프트 끝에 `[참고: 과거 지식 — 이번 요구사항과 관련 없으면 무시하라. 요구사항과 충돌하면 요구사항이 우선이다]` 헤더의 섹션으로 덧붙임. 검색은 FTS5 키워드 + (옵션) 임베딩 하이브리드 (검색 정책은 아래 "지식 검색 정책")
2. **HITL 승인**: 사용자가 [실행/승인] / [기획수정] / [작업중단] 중 선택. 주입된 지식 목록이 번호와 함께 표시되며 숫자·영문 키(`1`~`9`, 10번째부터 `a`~`z`)로 항목별 제외/복귀를 토글 (제외 목록은 세션에 저장)
3. **Phase 2 - Builder**: `opencode run --agent build --auto "{prompt}" -f {filename}` 실행 -> 기획서 기반 코드 구현
   - 검증 중복 방지: `--agent build`로 opencode 기본 build 에이전트를 지정해 플러그인(oh-my-opencode-slim 등)이 바꾼 기본 에이전트(orchestrator)를 우회하고, 프롬프트로 빌드·테스트 확인만 하고 리뷰/검증 서브에이전트는 호출하지 말라고 지시한다 (독립 검증은 Verifier 담당). 조사·문서 작성 작업도 서브에이전트로 나누지 말고 직접 수행하며 서브에이전트를 띄우는 스킬(`deep-research` 등)을 로드하지 말라고 지시한다 (조사 전용 작업에서 서브에이전트 6개가 병렬 실행되어 5시간 한도가 소진된 문제 대응). 프롬프트 지시라 강제는 아니며, 강제가 필요하면 opencode에 dev-flow 전용 에이전트를 따로 만들어 거기에만 `subagent` deny를 걸고 builder args의 `--agent`를 그 이름으로 바꾼다 (`agents.build`에 걸면 opencode 단독 사용까지 막히므로 금지). opencode 단독 실행 시 동작에는 영향 없음
   - 출력 최소화 지시: 큰 문서는 목차부터 보고 필요한 절만 읽기, 대조·집계는 스크립트로 불일치만 출력, 긴 결과는 임시 파일에 저장, 독립 조회는 묶어 실행, 조사·점검은 판정 즉시 근거를 산출 문서에 기록 (코드 변경 0줄 점검 작업이 압축 없이 38만 토큰까지 쌓여 5시간 한도를 소진한 문제 대응). opencode의 자동 압축은 모델 창의 85%에서야 걸리므로 100만 토큰 창 모델은 opencode 설정 `compaction.buffer`(예: `880000` → 12만에서 압축)로 앞당긴다
   - Builder 재시도 시 추가 지식(프로젝트 `failure_fix` 최대 3, 공통 `build_fix` 최대 3)을 기존 집합에 더해 피드백과 함께 주입. 재시도 질의는 요구사항 + 판정의 이슈·수정 요청 내용만(라벨·근거·Verifier 원문 제외, 문자열 폴백 판정은 요구사항만). 예산 소진 후 `[다시 시도]`로 Builder에 재진입할 때도 같은 질의로 추가
4. **로컬 사전 검증 (P2-1, 선택)**: `preVerify.enabled: true`이고 `commands`가 있으면 Builder 완료 직후 Verifier LLM 호출 전에 설정된 `sh` 명령을 순차 실행한다 (Stage는 Builder 유지, `preVerifying` 하위 상태). 전부 exit 0이면 기존 Verifier로 진행, 하나라도 실패/시간 초과하면 Verifier를 거치지 않고 명령·exit·출력 꼬리 피드백으로 Builder를 재시도한다 (예산 소진 시 `[다시 시도]` / `[중단]`). 원문은 Builder 실행 로그에 보존되고 `preverify_started/passed/failed` 이벤트가 기록된다. 기본은 꺼져 있어 미설정 시 기존 경로와 동일
5. **Phase 3 - Verifier**: `claude --print --dangerously-skip-permissions "{prompt}"` 실행 -> 구현 검증 (JSON 판정 우선, `VERIFICATION_PASSED` 문자열은 폴백)
   - Verifier 프롬프트에는 공통 `rule`(최대 5)을 주입
   - Verifier 통과 직후 **Curator**(`agents.curator`)가 백그라운드로 실행되어 공통 지식 후보(`pending`)를 추출. 실패·한도 초과는 경고 한 줄 후 계속 진행, 원문은 `.dev-flow/logs/curator/`와 `executions/`에 보존
6. **완료**: 기획서 파일 리네임 -> (옵션) 변경 파일 검토 후 민감 파일 제외 커밋 -> push

## PLAN 모드 (기획 전용)

Idle에서 `alt+p`로 BUILD/PLAN을 전환한다. 모드는 `.dev-flow/mode`에 저장되어 재시작·작업 종료 후에도 유지된다 (파일이 없거나 읽을 수 없으면 BUILD). Idle 제목에 `[BUILD]`/`[PLAN]`이 표시되고 PLAN은 분홍(213), BUILD는 초록(46)이다. 전환 시 `🔁 모드: …` 로그와 `mode_changed` 이벤트가 남는다.

1. **Planner**: `agents.planner`(기본 `claude --print --model opus --dangerously-skip-permissions "{prompt}" | tee {filename}`)가 업무 폴더 `.dev-flow/plans/{YYYYMMDD}_{hash7}_TEMP/PLAN_TEMP.md`에 Markdown 기획서를 쓴다. 지식 주입·`alt+k`는 Architect와 동일. 코드는 수정하지 않도록 지시하며 첫 줄은 `# 제목`, 둘째 줄 근처에 `<!-- slug: xxx_yyy -->`를 요구한다
2. **검증**: JSON 스키마 대신 최소 검증만 한다 (비어 있지 않을 것, `# ` 제목 줄 존재, 전체를 감싼 코드펜스는 벗김). 실패 시 원문을 `.raw.txt`로 보존하고 재시도 예산을 공유해 재시도
3. **HITL**: `[승인]` / `[기획수정]` / `[작업중단]` (BUILD의 `[실행/승인]`과 같은 동작 버튼이지만 실행 없이 저장만 하므로 라벨이 다름). 미리보기는 제목과 앞부분 최대 5줄. 지식 제외 토글은 `[기획수정]`으로 Planner를 다시 실행할 때 반영된다 (요구사항을 바꿔 재제출해도 다시 검색된 항목 중 이전에 제외한 항목은 계속 제외). `[기획수정]`은 첨부(아래)를 유지한다
4. **승인 시**: `PLAN_TEMP.md`를 `PLAN.md`로 리네임하고 업무 폴더를 `{YYYYMMDD}_{suffix}/`로 확정 리네임(suffix 규칙은 `SummarizePlanFilename`과 같고 충돌 시 `_2`… — `agent.FinalizeWorkDir`/`UniquePlanPath`), `work.json`을 `status: planned`·`origin: plan`으로 기록 (업무 폴더를 못 만든 경우의 평면 `PLAN_{YYYYMMDD}_{suffix}.md` 흐름·기존 평면 파일은 그대로 읽힘) → 프로젝트 지식에 `plan` 종류로 적재(실패는 경고만) → `gitAutoCommit`이면 커밋 검토 (커밋 검토 중 종료 후 복구된 세션처럼 이미 확정된 기획서로 다시 승인하면 리네임·적재를 건너뛰고, `[작업중단]`도 TEMP가 아닌 기획서는 지우지 않는다). **Builder·Verifier·Curator·`_RESULT.json`은 실행하지 않는다**
   - 커밋 대상은 기획서 md뿐 — 업무 폴더면 `PLAN.md`와 `work.json` 두 개 (`git.ExecuteCommitPaths` — 지정 경로만 `git commit -- <path>`, 미리 stage된 다른 항목은 index에 그대로 남음, 민감 패턴이면 중단). 커밋 메시지는 `docs: {폴더명}`(평면 파일이면 `docs: {파일명에서 .md 제거}`). 저장소 하위 디렉터리에서 실행해도 경로를 저장소 루트 기준으로 바꿔 비교한다. 커밋 검토 화면에는 이 대상 파일만 보이고, md 외 변경이 있으면 "커밋에 포함되지 않음" 경고가 표시됨. 이어서 기존과 같이 push 확인
   - 그 뒤(또는 Git 흐름이 없으면 바로) `[완료]` / `[이어서 구현 (BUILD)]` 버튼 표시

### PLAN → BUILD 연결 (기획서 첨부)

- **`[이어서 구현 (BUILD)]`**: 방금 저장한 md를 첨부하고 **같은 업무**의 1단계 구현을 **이번 작업 하나만** BUILD로 돌리는 대기 Idle로 간다 (업무 `planned`→`active`) (`[BUILD · 이번 작업만]` + `📎 첨부: …`). 요구사항은 비워도 Enter로 진행되며 이때 Requirement는 `첨부 기획서({파일명})를 구현하라`, 입력한 내용은 Requirement를 대체하지 않고 `[추가 지시]`로 붙는다 (`planned` 업무의 1단계에는 `[진행 중 업무]` 섹션을 넣지 않아 프롬프트는 기존 첨부 흐름과 같음). `Esc` 또는 `alt+p`로 취소하면 첨부를 해제하고 저장된 모드(PLAN)의 Idle로 돌아간다. 작업이 끝나면 저장된 모드(PLAN)로 돌아온다. 대기 상태는 세션에 저장되지 않는다
- **`alt+o`** (BUILD Idle 전용, PLAN에서는 동작 없음): 평면 `.dev-flow/plans/PLAN_*.md` + 업무 폴더 `*/PLAN.md`(TEMP 제외) 최신순 선택 목록 (업무 항목은 업무 제목·진행률 표시). 업무 `PLAN.md`를 고르면 `/next`로 그 업무를 고른 것과 같고(입력창 내용은 `[추가 지시]`, 이미 done/abandoned면 새 업무로 복사), 평면 md를 고르면 새 업무 폴더에 `PLAN.md`로 **복사**해(원본 유지, `origin: attach`) 시작한다. ↑/↓ 선택, Enter 첨부, Esc 취소. 이미 첨부가 있으면 첫 항목 `(첨부 해제)`로 해제. 목록이 열려 있는 동안 모든 키는 목록이 받는다 (모달). PLAN으로 `alt+p` 전환하면 대기 중인 첨부는 해제된다
- **스냅샷**: 첨부하는 순간 md 내용을 세션(`attachedPlan`: 경로+내용)에 저장하고 재시도·`[기획수정]`·세션 복구는 이 스냅샷을 쓴다 (원본이 바뀌거나 지워져도 무관). 크기 상한 100,000바이트 (프롬프트가 환경변수로 전달되는 제약) — 초과 시 첨부 거절
- **Architect 프롬프트**: 첨부가 있으면 md **원문 전체**를 `[첨부 기획서 — …]` 섹션으로 덧붙임 (지식 `maxChars` 제한 없음). 첨부가 없으면 프롬프트는 기존과 바이트 단위로 동일. 지식 검색 결과에서 첨부 기획서 자신의 `plan` 항목은 제외
- 이후 HITL·Builder·Verifier·재시도는 BUILD와 동일하고, 완료 시 `_RESULT.json`에 `source_plan`(작업 디렉터리 상대 경로, 예: `.dev-flow/plans/PLAN_….md`; 업무 작업이면 그 업무의 `PLAN.md`)이 추가된다. 첨부는 작업 종료·중단 시 해제
- **세션 복구/사용량 한도**: 세션에 작업의 `mode`·`attachedPlan`을 omitempty로 저장 (없으면 BUILD, v2 호환). 복구는 시작 당시 모드를 따른다. 별도 Stage는 없고 기존 Stage + 작업 모드로 분기하므로, PLAN 사용량 한도 시 `pendingDecision`은 `usage:architect`다 (재개 시 작업 모드 `plan`으로 PLAN 흐름에 진입, 로그에는 `기획서 작성`으로 표시)
- 이벤트: `mode_changed`, `plan_doc_saved`, `plan_attached` (업무 이벤트는 파이프라인 흐름 1단계 참조)

## 외부 의존 CLI (필수 설치)

- `claude` - Claude Code CLI (`claude` 명령어)
- `opencode` - OpenCode CLI (`opencode` 명령어)

## 설정 (`.dev-flow/config.json`)

설정은 3단계 레이어 병합 방식으로 로드됩니다: Default → Global → Local

### 3단계 설정 병합 순서

1. **DefaultConfig()** - 코드 내 하드코딩된 기본값
2. **Global Config** - 사용자 전역 설정 (`~/.config/dev-flow/config.json`)
3. **Local Config** - 프로젝트별 설정 (`{CWD}/.dev-flow/config.json`)

상위 레이어에서 명시된 값만 하위 레이어 값을 덮어씁니다. 명시되지 않은 필드는 하위 레이어 값이 유지됩니다.

### 전역 설정 경로

전역 설정 파일 위치는 다음 순서로 결정됩니다:

1. `XDG_CONFIG_HOME` 환경변수가 설정된 경우: `$XDG_CONFIG_HOME/dev-flow/config.json`
2. `DEV_FLOW_CONFIG_HOME` 환경변수가 설정된 경우: `$DEV_FLOW_CONFIG_HOME/config.json`
3. 기본값 (Linux/macOS): `~/.config/dev-flow/config.json`

### 로컬 설정 경로

- `{project_dir}/.dev-flow/config.json`
- 이전 버전의 루트 `dev-flow.config.json`은 시작 시 `.dev-flow/config.json`이 없으면 자동 이동됨 (`config.MigrateLegacyFiles`, `.dev-flow-state.json`·`.dev-flow-rag.json`도 동일)

### 설정 병합 규칙

- **스칼라 필드** (maxRetries, gitAutoCommit 등): 상위 레이어에서 명시된 경우에만 덮어씀
- **agents 맵**: 키(architect/builder/verifier/planner/curator) 안에서 **필드 단위**로 병합 (`mergePartialAgentConfig`) — 상위 레이어가 명시한 필드(name/cmd/args/usePty/promptInput/fallbacks)만 덮어쓰고 생략한 필드는 하위 레이어 값 유지. `fallbacks`는 명시하면 목록 통째 교체, 생략하면 상속, `[]`이면 대체 끔. 예외: `promptInput`은 사용자 레이어가 한 번도 명시하지 않으면 기본값(stdin)을 상속하지 않고 `"arg"`

### UI 언어 (`language`)

TUI·CLI 사용자 표시 문자열은 `internal/i18n` 카탈로그(`messages_ko.go`·`messages_en.go`)에서 가져온다.

- `language`: `auto`(기본)·`ko`·`en`. 스칼라 병합 규칙을 따른다(상위 레이어가 명시할 때만 덮어씀). 알 수 없는 값은 `auto`로 정규화하고 경고를 남긴다.
- 결정 순서: 설정 `ko`/`en` 명시 → `DEV_FLOW_LANG` → `LC_ALL` → `LC_MESSAGES` → `LANG`. `ko*`는 한국어, 그 밖의 비어 있지 않은 값은 영어, 아무 값도 없으면 영어(공개 기본값).
- UI 카탈로그 비대상(데이터 계약): 이벤트 이름, `_RESULT.json` 키, 세션 `pendingDecision` 값, 로그 카테고리, `LogError` 본문(파일 전용). 에이전트 프롬프트와 그 파생 문자열(재시도 피드백 헤더, `StageRequirement`·`ArchitectWorkSection`)은 UI 카탈로그에 넣지 않으며, 언어는 `promptLanguage`가 따로 결정한다(아래 절).
- 새 사용자 표시 문자열은 ko·en 두 카탈로그에 함께 추가한다(키 규칙 `영역.의미`, 예: `button.approve`). `TestCatalogParity`가 누락 키와 포맷 동사 불일치를 잡는다.
- 2단계 완료: TUI 로그·상태 메시지 전체 영문화. `mainmodel_i18n_scenario_test.go`(`TestEnglishScenarioNoHangul`)가 en 모드 렌더링에 한글이 없는지 검증한다.
- 신규 코드 주석은 영문으로 쓰고, 기존 한글 주석은 단계적으로 번역한다.
- 4단계 완료: 패키지 doc 전체와 `rag`·`internal/workflow`·`internal/agent` 주석을 영문화했다. 잔여 한글 주석은 `scripts/count-korean-comments.sh`로 추적한다.
- 상세: `docs/i18n-policy.md`

### 프롬프트 언어·에이전트 로케일 (`promptLanguage`·`agentLocale`)

에이전트 프롬프트(Architect·Planner·Builder·Verifier·Curator와 파생 문자열)는 UI 카탈로그와 분리되어 있고, 언어는 `promptLanguage`가 따로 결정한다.

- `promptLanguage`: `ko`(기본)·`en`. 스칼라 병합 규칙을 따르고 알 수 없는 값은 `ko`로 정규화한다. UI `language`의 `auto` 해석과 연동하지 않는다 — 프롬프트는 명시적으로 `en`을 골라야 바뀐다.
- `en`이면 영문 프롬프트 세트(`internal/workflow/prompts_en.go`, `internal/knowledge`의 Curator·지식 섹션)를 쓴다. 범위: Architect·Planner·Builder·Verifier 프롬프트와 첨부 섹션, `AttachmentRequirement`, `StageRequirement`·`ArchitectWorkSection`, 재시도 피드백 헤더·`truncatedFeedbackMarker`·실행 로그 라벨, `[이전 시도 요약]`·시도 유형 라벨, 지식 섹션(`sectionHeader`·`kindLabels`), Curator 프롬프트, `ExtraInstructionPrefix`(`[추가 지시]`→`[Additional instructions]`). ko 분기는 기존 리터럴과 바이트 단위로 같다.
- 단계 표기는 ko `전체 N단계 중 K단계`, en `Stage K of N`을 쓰며 `workflow.ParseStageMarker`가 대소문자 무관하게 둘 다 인식한다.
- 데이터 계약은 언어와 무관하게 고정한다: `VERIFICATION_PASSED`, JSON 키(`title`/`slug`/`summary`/`tasks`/`next_stages`, `passed`/`issues`/`fix_requests`/`evidence`), `# Title` 첫 줄·`<!-- slug: …>` 주석, Curator JSON 스키마, kind 값(`rule`·`build_fix`). 지식 적재 제목·중복 판별 키는 저장된 기존 항목과 일치해야 하므로 en 모드에서도 ko 형식을 쓴다(`workflow.StageRequirementKo`).
- `agentLocale`: `force`(기본)·`inherit`. `force`는 현행대로 자식 에이전트 프로세스의 `LANG`을 `ko_KR.UTF-8`로 강제한다(에이전트 출력 인코딩 계약). `inherit`은 main.go가 캡처한 원래 `LANG`/`LC_ALL`/`LC_MESSAGES` 중 실효 로케일이 UTF-8(대소문자 무관 `UTF-8`/`utf8` 포함)일 때만 자식 환경의 강제를 원래 값으로 되돌린다 — UTF-8이 아니거나 값이 없으면 `force`와 같다.
- 검증: `internal/workflow/prompts_en_test.go`(en 무한글·계약 토큰·ko 바이트 고정), `internal/knowledge/prompt_lang_test.go`(Curator·지식 섹션·적재 키 언어 독립), `internal/workflow/stage_marker_test.go`.

### 예시: 병합 동작

**Global Config** (`~/.config/dev-flow/config.json`):
```json
{
  "maxRetries": 5,
  "gitAutoCommit": true,
  "gitAutoPush": false,
  "agents": {
    "architect": {
      "cmd": "claude",
      "args": ["--print", "--dangerously-skip-permissions", "{prompt}", "|", "tee", "{filename}"]
    }
  }
}
```

**Local Config** (`./.dev-flow/config.json`):
```json
{
  "gitAutoPush": true,
  "agents": {
    "builder": {
      "name": "CustomBuilder",
      "cmd": "mybuilder",
      "args": ["run", "{prompt}"]
    }
  }
}
```

**병합 결과**:
- `maxRetries`: 5 (전역에서 정의)
- `gitAutoCommit`: true (전역에서 정의)
- `gitAutoPush`: true (로컬이 전역 값 덮어씀)
- `agents.architect`: 전역 설정 유지
- `agents.builder`: 로컬 설정 (전역/기본값 교체)
- `agents.verifier`: DefaultConfig() 기본값 유지

### 지식(RAG) 설정과 Curator

```json
{
  "rag": {
    "enabled": true,
    "minScore": 0.3,
    "maxChars": 4000,
    "embedding": {
      "enabled": false,
      "baseURL": "http://localhost:11434/v1",
      "model": "bge-m3",
      "apiKeyEnv": "",
      "timeoutMs": 3000
    }
  },
  "agents": {
    "curator": { "name": "Claude Code", "cmd": "claude", "args": ["--print", "{prompt}"] }
  }
}
```

- `rag.enabled: false`이면 저장소를 열지 않고 지식 주입·적재·Curator가 모두 꺼짐
- `rag.minScore`: 검색 하한선(미만은 제외, 기본 0.3 — 회귀 테스트 `internal/knowledge/relevance_test.go`에서 관련 항목 최저 0.5·무관 항목 0건 측정 후 보수적으로 결정), `rag.maxChars`: 주입 섹션 글자 수 상한(초과 시 항목 단위 제외)
- `rag.embedding`: OpenAI 호환 `/embeddings` 엔드포인트. 기본은 꺼짐(키워드 검색만). `apiKeyEnv`는 API 키를 담은 환경변수 이름. 모델을 바꾸면 `dev-flow knowledge reindex`
- **로드 시 정규화** (`config.NormalizeRAG`): `maxChars<=0`→4000, `embedding.timeoutMs<=0`→3000, `minScore<0`→0, 임베딩이 켜졌는데 `baseURL`/`model`이 비면 임베딩만 끔(키워드 검색 유지). 첫 실행 위자드는 현재 설정을 복사해 위자드 필드만 바꿔 저장(`rag`를 0 값으로 덮어쓰지 않음)
- **임베딩 차단기**: 질의는 검색 호출당 한 번만 임베딩(세 검색이 벡터 공유). 임베딩이 한 번 실패하면 그 작업이 끝날 때까지(`resetWorkflow`) 검색·적재 모두 임베더를 부르지 않고 키워드로 대체 — 경고 한 줄(`⚠️ 임베딩 서버 응답 없음 — 이번 작업 동안 키워드 검색으로 대체`)·에러 로그·`knowledge_embedding_fallback` 이벤트는 작업당 1회
- `agents.curator` 기본 args는 `["--print", "{prompt}"]` — Curator는 텍스트만 읽고 JSON을 출력하므로 권한 우회 플래그가 없다
- **병합 규칙**: `rag`는 필드 단위로 병합(`embedding`도 필드 단위) — 상위 레이어에서 명시한 필드만 덮어씀. `agents.curator`는 다른 에이전트와 같이 키 단위 전체 교체

### 설정 초기화 API

#### `InitGlobalConfig() error`

전역 설정 파일을 초기화합니다.

- 전역 설정 디렉터리 생성
- `DefaultConfig()`를 JSON으로 직렬화하여 저장
- 이미 파일이 존재하면 에러 반환

```go
if err := config.InitGlobalConfig(); err != nil {
    log.Fatal(err)
}
```

#### `InitLocalConfig() error`

프로젝트별 설정 파일을 초기화합니다.

- 현재 작업 디렉터리에 최소 템플릿 생성
- 이미 파일이 존재하면 에러 반환

```go
if err := config.InitLocalConfig(); err != nil {
    log.Fatal(err)
}
```

### 설정 파일 예시

```json
{
  "maxRetries": 3,
  "gitAutoCommit": true,
  "gitAutoPush": false,
  "includeGitContext": true,
  "agents": {
    "architect": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"]
    },
    "builder": {
      "name": "OpenCode",
      "cmd": "opencode",
      "args": ["run", "--agent", "build", "--auto", "\"{prompt}\"", "-f", "{filename}"]
    },
    "verifier": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "--dangerously-skip-permissions", "{prompt}"]
    },
    "planner": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "--model", "opus", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"]
    }
  }
}
```

### 실행 제어 설정 (promptInput / preVerify / checkpoint / timeouts)

위 예시의 `agents`와 함께 프롬프트 전달 방식과 실행 안전 장치를 설정할 수 있다. 네 항목 모두 미설정 시 기존 동작과 같다.

```json
{
  "agents": {
    "architect": { "cmd": "claude", "args": ["--print", "{prompt}"], "promptInput": "stdin" }
  },
  "promptLanguage": "ko",
  "agentLocale": "force",
  "preVerify": {
    "enabled": true,
    "commands": ["go test ./...", "go vet ./..."],
    "stopOnFirstFailure": true,
    "timeoutSeconds": 60,
    "maxFeedbackBytes": 8000
  },
  "checkpoint": { "enabled": true },
  "timeouts": {
    "stallSeconds": 45,
    "stages": { "architect": 300, "planner": 300, "builder": 600, "verifier": 300 }
  },
  "update": {
    "enabled": true,
    "checkOnStartup": true,
    "checkIntervalHours": 24,
    "repo": "selfesteem/dev-flow",
    "branch": "main",
    "channel": "commit",
    "sourceDir": "",
    "timeoutMs": 5000
  },
  "retention": {
    "enabled": true,
    "onStartup": true,
    "executions": { "maxAgeDays": 30, "maxCount": 200, "maxTotalMB": 200, "keepRecent": 20 },
    "tempPlans": { "maxAgeDays": 14 },
    "errorLogMaxMB": 5
  }
}
```

- **`promptInput`** (에이전트별, P0-2): `"arg"`(기본) / `"stdin"` / `"file"`. claude 계열 기본 에이전트(architect·verifier·planner·curator)는 `"stdin"`이 기본이다. `"arg"` 모드에서 프롬프트가 32KB(`agent.LargePromptThreshold`)를 넘으면 임시 파일(`"file"`)로 자동 폴백해 `MAX_ARG_STRLEN` E2BIG을 피한다. args에 `{prompt_file}`을 쓰면 자동 폴백 없이 항상 파일 경로로 치환된다. `"stdin"` + `usePty: true` 조합은 명령 생성 단계에서 거부된다 (PTY는 stdin을 프롬프트 전달에 쓸 수 없음). 사용자가 에이전트를 정의하면서 `promptInput`을 명시하지 않으면 `"arg"`가 유지된다 (상위 레이어의 stdin 기본을 상속하지 않음)
- **`promptLanguage`·`agentLocale`**: 위 '프롬프트 언어·에이전트 로케일' 절 참조. 미설정 시 각각 `ko`·`force`로 기존 동작과 같다
- **`preVerify`** (P2-1): Builder 완료 후 Verifier 호출 전에 `commands`의 `sh` 명령을 순차 실행한다. `enabled: false`(기본)이거나 `commands`가 비면 비활성. `stopOnFirstFailure: true`(기본)면 첫 실패에서 중단, `timeoutSeconds`(기본 60)는 명령별 제한시간, `maxFeedbackBytes`(기본 8000)는 실패 피드백에 붙일 출력 꼬리 상한
- **`checkpoint`** (P1-2, 옵션 B): `enabled: true`(기본)이면 Builder 실행 전 작업 시작 시점의 Git 스냅샷을 남겨 중단 시 `[작업 롤백]` / `[변경 유지]`를 선택할 수 있다. Git 저장소가 아니면 자동 비활성
- **`timeouts`** (P2-2): `stallSeconds`(기본 0=꺼짐, 음수는 0으로 정규화)는 마지막 출력 이후 무응답 시간 — 임계값에 도달하면 `[계속 대기]` / `[강제 종료 후 재시도]` 버튼을 띄우고 **사용자가 선택할 때까지 프로세스를 종료하지 않는다** (긴 명령 실행 중에는 정상이어도 조용할 수 있어 감지 즉시 SIGTERM은 오탐 위험). Claude 단계에서는 화면에 줄이 없어도 이벤트가 오면 응답으로 본다. `stages`는 `architect`/`planner`/`builder`/`verifier`별 최대 실행 초(기본 0=무제한)로, 초과 시 확인 없이 프로세스 그룹을 종료하고 같은 단계를 재시도한다 (Architect/Planner는 기존 crash 선택 경로 재사용). 필드 단위로 병합된다
- **`fallbacks`** (에이전트별, 설계 문서 23): 사용량 한도(429 계열, `DetectUsageLimit`) 또는 서버 혼잡(`DetectCapacityError` — `no capacity available`·`unavailable (code 503)`·`overloaded_error`, bare `503`은 무시)으로 — 전환 판정은 사용자 확인 없이 일어나므로 stderr·화면 출력 마지막 3줄·(Architect/Planner) 결과 파일만 보고 bare `429`도 쓰지 않는다(`DetectUsageLimitPhrase`, 테스트 로그 오탐 방지) — 단계가 **결과 없이** 끝나면(exit≠0, Architect/Planner 결과 파일 검증 실패, Verifier JSON 판정 없음) 다음 항목으로 같은 단계를 자동 재실행한다 — 재시도 예산·Requirement 불변, `🔀 {역할} {사유} → {대체}로 전환 (k/N)` 로그·`agent_fallback` 이벤트. 한도 전환은 작업이 끝날 때까지 유지(세션 `agentFallback`에 저장), 혼잡 전환은 그 단계 실행에만 쓰고 다음 단계는 다시 원래 위치부터. 전환해서 실행한 대체 항목 자체가 실행 불가(명령 미설치 등)면 다음 항목으로(한도로 고정된 항목이면 고정 위치도 함께 이동), 남은 항목이 없으면 즉시 중단 대신 `usage:` 일시 정지. 모두 소진하면 기존 처리(한도면 `usage:` 일시 정지 — 이때 `[다시 시도]`는 그 역할을 원래 설정부터, 혼잡이면 기존 crash/재시도 경로). 항목 형식은 에이전트 설정과 같고 중첩 fallbacks는 무시, `cmd`가 없거나 stdin+usePty이거나 Architect/Planner인데 `{filename}`이 없는 항목은 로드 시 제외(시작 시 `설정 경고` 출력·에러 로그). `/agents`로 CLI를 바꿔도 로컬 fallbacks(`[]` 포함, JSON 원문 그대로)는 보존. curator는 대상 아님. 미설정이면 기존 동작과 동일

  ```json
  "verifier": {
    "name": "Antigravity CLI", "cmd": "agy", "args": ["-p", "{prompt}", "--dangerously-skip-permissions"],
    "fallbacks": [
      { "name": "agy GPT-OSS", "cmd": "agy", "args": ["-p", "{prompt}", "--model", "gpt-oss-120b-medium", "--dangerously-skip-permissions"] },
      { "name": "OpenCode GPT", "cmd": "opencode", "args": ["run", "--model", "opencode/gpt-5.5", "--auto", "\"{prompt}\""] }
    ]
  }
  ```
- **`update`** (T2): GitHub 최신 버전 확인·자체 업데이트. `enabled`/`checkOnStartup`(기본 true)이면 TUI 시작 시 백그라운드에서 확인해 새 버전이 있으면 Idle 로그 한 줄 + 제목 배지(`⬆ 업데이트 있음`)로 안내한다 — 결과 캐시(`~/.config/dev-flow/update-check.json`)가 `checkIntervalHours`(기본 24) 안에 있으면 네트워크 호출을 건너뛰고, 실패는 `logger.LogError("UPDATE", …)`만 남긴다. `DEV_FLOW_NO_UPDATE_CHECK=1`으로 끌 수 있다. `channel`은 `commit`(기본, git ls-remote — 비공개 저장소도 사용자 git 자격 증명으로 동작, GIT_TERMINAL_PROMPT=0) 또는 `release`(GitHub API, `GITHUB_TOKEN`→`GH_TOKEN`→`gh auth token` 순 토큰). `sourceDir`은 `dev-flow update` 적용에 쓸 소스 저장소 경로(빈 값이면 빌드 시 ldflags 주입 경로). 0 이하 interval/timeout과 알 수 없는 channel은 `NormalizeUpdate`가 기본값으로 정규화한다. 필드 단위로 병합된다
- **`retention`** (T2~T4): `.dev-flow` 런타임 산출물 보존 정책(`internal/housekeeping`). `enabled`(기본 true)이 정리 기능 전체 스위치, `onStartup`(기본 true)이면 TUI 시작 시 백그라운드에서 자동 정리(하루 1회 — `.dev-flow/logs/.last-cleanup` 시각으로 24시간 중복 실행 방지, 세션 복구 판단 뒤 goroutine 실행). 정리 대상은 ① `logs/executions`의 실행 로그(`{id}.log`+`{id}.log.display` 쌍, curator 로그 포함 — mtime 최신순으로 `keepRecent`(기본 20, 최소 1)개는 항상 보존하고 나머지 중 `maxAgeDays`(기본 30)·`maxCount`(기본 200)·`maxTotalMB`(기본 200) 기준 초과분을 오래된 것부터), ② `plans/`의 고아 TEMP 기획서(`AI_PLAN_*_TEMP.json`·`PLAN_*_TEMP.md`)와 `*.raw.txt` 중 `tempPlans.maxAgeDays`(기본 14) 초과분, ③ `dev-flow-error.log`가 `errorLogMaxMB`(기본 5) 초과 시 `.1` 회전(백업 1개). 각 수치 0은 '그 기준 끔'. **보호 규칙(어떤 설정에서도 예외 없음)**: git 추적 파일, 세션(`state.json`, 복구 대기 포함)이 참조하는 실행 로그·기획서·첨부 기획서, `knowledge.db*`·`config.json`·`mode`·`state.json`·`sessions/`·`events.jsonl`·TEMP가 아닌 완료 기획서·`_RESULT.json`은 지우지 않는다. 심볼릭 링크는 따라가지 않고 `.dev-flow` 밖 경로는 거부. 삭제한 항목이 있으면 Idle 로그에 `🧹 정리: 실행 로그 N개·임시 기획서 M개 (X)` 한 줄, `cleanup_applied` 이벤트(trigger=startup) 기록. 정리 실패는 `logger.LogError("CLEANUP", …)`만 남기고 TUI·파이프라인을 막지 않는다(지식 부수 기능과 같은 원칙). `DEV_FLOW_NO_CLEANUP=1`이면 시작 시 자동 정리만 끈다(수동 `dev-flow clean`은 동작). 음수는 0으로, `keepRecent` 0 이하는 1로 정규화(경고 출력). 수동 정리는 아래 `dev-flow clean` 서브커맨드 참조. 필드 단위로 병합된다

## 주요 패턴 및 주의사항

- **Elm Architecture**: TUI는 Bubbletea의 Model/Update/View 패턴을 따른다
  - 상태 변경은 반드시 `tea.Msg`를 통해 `Update()` 함수에서 처리
  - 직접 상태를 mutation하지 말고 새 `Model` 값을 반환
  - 비동기 작업은 `tea.Cmd`로 감싸서 반환
  - Go routine에서 TUI 업데이트 시 `programInstance.Send()` 사용
- **세션 복구**: 비정상 종료 시 `.dev-flow/state.json`이 남아 있으면 자동 이어 실행하지 않고 `[이어서 진행]` / `[초기화하고 새로 시작]` 확인 버튼 표시. Linux에서는 PID 생존 검증으로 경고. 초기화하려면 버튼으로 폐기하거나 파일 삭제
- **멈춘 단계부터 이어가기** (`mainmodel_resume.go`): 기획 승인 뒤에 멈춘 작업은 재시작해도 Architect를 다시 실행하지 않는다. 세션 `stage`는 `architect`/`hitl`/`builder`/`preverify`(Builder 완료 후 로컬 사전 검증)/`verifier`/`commit`(검증 통과 후 커밋 검토·push)이며 단계 시작 즉시 저장하고 PID는 뒤이어 갱신한다
  - **창 닫기·ctrl+c**: `state.json`이 남아 다음 실행에서 `[이어서 진행]`. ctrl+c 뒤 `[변경 유지]`는 종료만 하고 세션·체크포인트를 그대로 둔다. 롤백 선택 화면에서 닫혔으면 재시작 시 `[이어서 진행]` / `[작업 롤백]` / `[변경 유지]`
  - **`[중단]`**: 다음 작업을 위해 `state.json`은 비우고, 멈춘 단계를 `.dev-flow/sessions/{업무 폴더명}.json`(`session.NewSuspendedRepository`, 커밋 제외)에 옮긴다. 다음 시작 때 한 번 `[이어서 진행]` / `[나중에]`로 묻고(`[나중에]`면 `offerDismissed`로 다시 묻지 않음), `/works`·`/next`·`alt+n`도 그 단계부터 시작한다(2단계 이상 포함). 이때 `[추가 지시]`를 붙이면 Builder부터. 이어가기·새로 기획·업무 종료·초기화 시 파일을 지운다
  - **`[작업 롤백]`**: Builder 결과가 사라졌으므로 보존된 기획서의 승인 화면부터(시작 시 묻지 않음)
  - 재시도 횟수·이력·전환한 에이전트는 유지하고, 예산을 다 쓴 상태였으면 `[다시 시도]`와 같이 연장한다. 이어가는 Builder 프롬프트에는 `[이어서 진행]` 문구(`workflow.BuilderResumeNote`)가 붙는다. 기획서 파일이 없으면 자동으로 다시 기획하지 않고 멈춘다
- **기획서 파일명 (기존 평면 형식 — 업무 폴더를 쓰지 못한 경우·기존 파일)**: `.dev-flow/plans/AI_PLAN_{YYYYMMDD}_{hash}_TEMP.json` 형식으로 생성, Builder 재시도 동안 TEMP 이름 유지 → **Verifier 통과 시에만** `AI_PLAN_{YYYYMMDD}_{suffix}.json`으로 리네임 (`agent.SummarizePlanFilename`). suffix 규칙(모두 `[a-z0-9_]`, 최대 40자, 단어 경계 절단): ① 기획서 JSON `slug`(Architect 프롬프트가 영문 slug 요구) → ② 순수 ASCII `title` → ③ TEMP 해시 → ④ `plan`. 같은 이름의 다른 기획서가 있으면 `_2`, `_3`… 접미 (`agent.UniquePlanPath`, 덮어쓰기 방지). `[기획수정]` 후 다른 요구사항을 제출하면 이전 TEMP 기획서와 `.raw.txt`를 삭제 (재제출 시점에 정리 — 그 전 종료 시 세션 복구용으로 보존, TEMP 형식이 아닌 파일은 삭제 안 함). 스키마 검증 실패 원문은 `.dev-flow/plans/{같은이름}.raw.txt`로 보존 (git 커밋 제외)
- **PLAN 기획서 파일명 (기존 평면 형식)**: `.dev-flow/plans/PLAN_{YYYYMMDD}_{hash}_TEMP.md` → 승인 시 `PLAN_{YYYYMMDD}_{suffix}.md` (slug 주석 → ASCII 제목 → 해시 → `plan`, 충돌 시 `_2`…). `[기획수정]` 후 다른 요구사항을 제출하면 이전 TEMP와 `.raw.txt`를 정리. PLAN 커밋은 md 하나만 대상이며 `.dev-flow/mode`는 런타임 산출물로 자동 커밋에서 제외
- **업무 폴더 파일명** (신규 기본, 설계 문서 29): `.dev-flow/plans/{YYYYMMDD}_{요구사항 해시7}_TEMP/` → 확정 시 `{YYYYMMDD}_{suffix}/`(suffix 규칙은 평면과 같음, 충돌 시 `_2`…). 안에 `work.json`(id·title·origin(build|plan|attach)·requirement·sourcePlan·status·stages[], 원자적 쓰기)·`PLAN.md`(PLAN 시작·첨부 때만)·`stage{K}_TEMP.json`→`stage{K}.json`·`stage{K}_RESULT.json`·`stage{K}_TEMP.raw.txt`. 폴더 리네임은 업무당 한 번뿐이며 직후 세션(`work`: dir·stage·stageRequirement·extra, omitempty)·work.json 경로를 갱신. `[기획수정]` 후 입력은 2단계 이상에서 `[추가 지시]`로 붙고(새 입력이 이전 추가 지시를 대체) `[진행 중 업무]` 섹션은 유지. 1단계 전에 다른 요구사항을 재제출하면 이전 TEMP 폴더를 정리하고 새로 만든다. `*_TEMP/` 폴더는 이어가기 목록에 나오지 않는다 — 단, 승인된 `stage1_TEMP.json`이 스키마 검증을 통과한 채 남은 재개 가능 폴더(`agent.ResumableTempWork`)는 `(중단됨)` 항목으로 나온다
- **`_RESULT.json`·커밋·지식 키 (업무)**: `_RESULT.json`에 `work`(폴더 상대경로)·`stage`(`"2/3"`)가 omitempty로 추가되고 `source_plan`은 업무 `PLAN.md`. BUILD 커밋 메시지 기본값에 단계가 2개 이상이면 ` [K/N]`이 붙는다. BUILD 커밋의 런타임 산출물 자동 제외(`IsRuntimeArtifact`)는 업무 폴더의 `stage{K}_TEMP.json`·`*.raw.txt`·`*_TEMP/` 폴더와 평면 TEMP 기획서를 아우르며, 평면 파일명 판정은 `agent.IsTempPlanFile`과 일치한다(PLAN 커밋 `ExecuteCommitPaths`는 지정 경로만 커밋하므로 이 필터 영향 없음). 지식 적재·중복 판별 키와 첨부 기획서 자신 제외는 plans 기준 상대경로(`PlanKey` — 평면 파일은 파일명 그대로라 기존 키와 같음)를 쓰고, 단계가 2개 이상인 업무의 적재 제목은 `{업무 제목} — K단계: {단계 제목}`. `knowledge backfill`은 평면 파일에 더해 `*/stage*.json`(TEMP·RESULT 제외)과 `*/PLAN.md`를 적재
- **업무 폴더 정리** (`housekeeping`): 업무 폴더 안의 TEMP 기획서·`*.raw.txt`도 기존 `tempPlans.maxAgeDays` 기준으로 대상이 된다. `*_TEMP/` 폴더는 안에 `work.json`·TEMP·raw 파일뿐일 때만(`agent.TempWorkDirDisposable`) 통째로 지운다 — 확정 파일(`stage{K}.json`·`_RESULT.json`·`PLAN.md`)이 든 폴더(확정 리네임 실패 등)는 폴더째 지우지 않고 TEMP·raw 파일만 개별 삭제한다. 재개 가능(승인된 1단계 기획서 보존, `agent.ResumableTempWork`) TEMP 업무 폴더는 폴더째·기획서 단위 정리에서 제외하고 `*.raw.txt`만 maxAge로 정리한다(폴더 삭제 직전 TOCTOU 재확인에서도 거부 — `x` 두 번으로 `abandoned`가 되면 기존 규칙으로 복귀). 세션 참조·git 추적 보호는 동일하며 `[초기화하고 새로 시작]`·작업 중단의 TEMP 폴더 정리도 같은 규칙을 따른다 (확정 파일이 있으면 임시 파일만 정리하고 경고)
- **검증 결과 파일**: Verifier 통과 시 `.dev-flow/plans/{최종기획서명}_RESULT.json`에 판정(passed/found_by/issues/fix_requests/evidence)·시도 횟수·시각·실행 로그 경로 저장 (`agent.WriteVerificationResult`, 문자열 폴백 판정이면 출력 꼬리 30줄 포함). `verified_by`에 판정한 Verifier의 name·cmd·model(args의 `--model`/`-m` 값)을 기록 — 대체 전환 시 어느 모델이 판정했는지 구분. args 원문은 키·토큰이 들어 있을 수 있어(자동 커밋·push 대상) 남기지 않는다. 기획서와 함께 커밋 대상
- **역할별 토큰 사용량** (`internal/usage`, `mainmodel_usage.go`): Verifier 통과 시 이번 작업의 모든 실행(Execution — `cmd`에 대체 전환이 반영된 실제 CLI 기록)을 역할별로 묶어 `_RESULT.json`의 `usage`(`method`·`roles.{역할}`: cli·executions·measured_executions·input/output/cache_read/cache_write/reasoning/total_tokens·cost_usd·api_calls·subagent_sessions·models, `notes`)에 기록하고 Idle 로그에 `📊 토큰 사용량: architect(claude) 12k · builder(opencode) 6.6M · …` 한 줄을 남긴다. dev-flow는 출력을 텍스트로만 받으므로 각 CLI의 로컬 기록을 **실행 시작~종료 시간 구간 + 작업 디렉터리**로 걸러 합산한다: claude는 `$CLAUDE_CONFIG_DIR/projects` 또는 `~/.claude/projects`·`~/.config/claude/projects`의 `{cwd의 영숫자 외 문자를 -로}` 폴더 jsonl(assistant 줄, `message.id+requestId` 중복 제거, `<synthetic>` 제외, isSidechain 파일=서브에이전트), opencode는 `$XDG_DATA_HOME/opencode/opencode.db`(기본 `~/.local/share/opencode/`, `OPENCODE_DB` 환경변수가 있으면 그 경로)를 읽기 전용으로 열고 테이블 목록으로 형식을 고른다 — 2.x는 `session_v2`·`session_message`(type `assistant`·`compaction`, data의 `model{id,providerID}`), 1.x는 `session`·`message`(data.role=assistant), 둘 다 있으면 이중 집계를 막으려고 2.x만 읽는다(토큰 0 제외, 세션 `directory`=cwd, `parent_id` 있으면 서브에이전트). 어느 형식도 아니면 notes에 "지원하지 않는 opencode 버전"을 남긴다. 그 밖의 CLI(agy 등)는 `notes`에 "사용량 수집 미지원"만 남긴다. 같은 디렉터리에서 같은 CLI를 동시에 따로 쓰면 그 사용량도 섞인다(시간 구간 기준의 한계). 수집 실패는 notes에만 남고 완료 흐름을 막지 않는다. notes에는 경로를 넣지 않는다(결과 파일은 커밋·push 대상). PLAN 모드는 결과 파일이 없어 기록하지 않는다
- **로그 파일**: `.dev-flow/logs/dev-flow-error.log`에 기록됨. 구조화 이벤트는 `.dev-flow/logs/events.jsonl`, 에이전트 실행 원문은 `.dev-flow/logs/executions/{실행ID}.log`
- **지식 검색 정책** (`rag/search.go`): 저장소 스키마 v2(`entries.search_text`, Open 시 v1→v2 멱등 이전 — 기존 행은 title+body로 채움). 키워드(FTS5 trigram·LIKE)와 임베딩은 **검색 텍스트**(`Entry.SearchText`: 제목·요구사항·요약·작업 제목·이슈/수정 내용 — "요구사항:"/"결과:"/"이슈 없음" 같은 라벨·상투 문구 제외)만 색인하고, 프롬프트에는 기존 본문(Body)을 주입. 질의는 흔한 2음절 불용어(수정·추가·개선·검증·결과·버그·테스트·재시도 등, `stopwords`)를 버리고 고유 토큰 최대 32개(`maxQueryTokens`)만 사용. 2음절 토큰으로만 걸린 항목은 서로 다른 2음절 토큰 2개 이상이 맞아야 점수를 받음(낱말 하나 겹침은 0점·제외). 점수 0 이하 항목은 버림. 프로젝트 항목(plan/result/failure_fix)의 중복 판별 키에는 최종 기획서 파일명이 포함되어 제목이 같은 다른 작업은 병합되지 않음. `knowledge_injected` 이벤트에 `ids`와 같은 순서의 `scores`(소수 3자리)
- **지식 섹션 비면 프롬프트 원형 유지**: 검색 결과가 0건이거나 `rag.enabled: false`/HITL에서 모두 제외하면 섹션을 삽입하지 않아 프롬프트가 기존과 바이트 단위로 동일
- **공통 지식은 승인분만 검색**: 공통 저장소(`~/.config/dev-flow/knowledge.db`)에서는 `status=approved`만 주입. Curator 후보는 `pending`으로 쌓이고 `dev-flow knowledge review`에서 승인해야 노출 (`rejected`는 같은 제안이 다시 들어와도 억제). 프로젝트 저장소(`.dev-flow/knowledge.db`)는 완료된 작업이 자동 적재됨
- **지식 부수 기능 실패는 파이프라인을 멈추지 않음**: DB 열기 실패·임베딩 오류·Curator 실패는 경고 한 줄 + `dev-flow-error.log` 기록 후 계속 진행. 지식 DB(`knowledge.db`, `-wal`, `-shm`)는 자동 커밋 제외
- **Git 미초기화 디렉토리**: Git 저장소가 아닌 경로에서 실행 시 `gitAutoCommit`이 자동으로 비활성화됨
- **로케일**: 한국어 출력을 위해 `LANG=ko_KR.UTF-8` 강제 설정됨
- **Claude 실시간 진행 줄** (`internal/agent/claudestream.go`): 화면에 보이는 실행(`RunAgentContext` → `RunRequest.Live`)에서 `cmd` 이름이 `claude`이고 `--print`/`-p`가 있으며 `--output-format`·`--input-format`·`--json-schema`가 없고 다른 명령으로 파이프하지 않으면, `BuildCommand`가 `--output-format stream-json --verbose --include-partial-messages`를 붙인다(설정·프리셋은 그대로 — `MatchAgentPreset` 영향 없음, `usePty`여도 파이프로 실행). `claudeStream`이 이벤트를 진행 줄(`AgentOutputMsg.Progress`)과 최종 답(`result` 이벤트, text 모드 출력과 같은 문자열)으로 나눈다. **진행 줄은 `runTail`·`VerifierOutput`에 넣지 않는다** — 명령·파일 내용의 `VERIFICATION_PASSED`나 한도 문구가 판정·감지에 섞이면 안 된다. `OutputFile`에는 최종 답만 쓴다. 이미 화면에 나온 답은 `Shown`으로 보내 다시 출력하지 않는다. 모르는 이벤트는 무시하고, 옵션을 거부하면(이벤트 없이 exit≠0 + 옵션 오류 문구) `PlainArgs`로 한 번 다시 실행한다. 보이는 줄이 없는 이벤트는 `AgentActivityMsg`(초당 최대 1회)로 무응답 기준 시각만 갱신하고 heartbeat 줄은 그대로 남긴다. Curator(`RunCapture`)는 대상이 아니다
- **진행 상태 표시**: 에이전트 단계 실행 중 하단 라벨에 경과 시간·마지막 출력 이후 시간·PID를 표시하고, 출력 없이 30초(`model.HeartbeatInterval`)가 지나면 로그 패널에 `⏳ 진행 중` 라인을 기록 (긴 생각·긴 명령처럼 보여줄 줄이 없는 구간 대응). 프로세스가 종료됐는데 결과가 오지 않으면 경고 라인 표시
- **무응답(Stall) 감지와 단계 제한시간** (P2-2): `timeouts.stallSeconds`가 설정되면 무응답 시 `[계속 대기]` / `[강제 종료 후 재시도]` 버튼으로 사용자 선택을 받고(선택 상태는 세션에 저장하지 않음), `timeouts.stages` 초과 시 확인 없이 프로세스 그룹을 종료한 뒤 `FailureTimeout`(재시도 허용)으로 같은 단계를 재시도한다. 종료 직전 `timedOutStage` 플래그를 세워 다음 `AgentDoneMsg`를 timeout으로 해석하며, Architect/Planner는 `crash:architect` 선택 경로를 재사용해 예산을 소진하지 않는다
- **사전 검증 실패 피드백** (P2-1): 로컬 명령 실패 시 exit/시간 초과와 출력 꼬리(`maxFeedbackBytes`, 라인 경계에서 자름)를 Requirement에 넣어 Builder를 재시도하고, 공유 재시도 예산·`AttemptKindPreVerify`(`로컬 검증 실패`) 이력·`retry_scheduled` 이벤트를 남긴다
- **작업 체크포인트·롤백** (P1-2): Builder 시작 전 스냅샷(`internal/git/checkpoint.go`)을 남기고 중단 확인에서 `[작업 롤백]` / `[변경 유지]`를 묻는다. 인덱스는 `git read-tree <IndexSha>`로 정확 복원하고 워킹 트리는 `.dev-flow`를 제외하고 복원한다. `PendingRollback`은 세션에 `"rollback"`으로 저장되어 재시작 후에도 선택 UI가 복구된다
- **사용량 한도 초과**: 해당 역할에 `fallbacks`가 남아 있으면 일시 정지 대신 다음 대체 에이전트로 전환한다(위 `fallbacks`). 그 밖에는 에이전트 출력 꼬리(20줄)·stderr·기획서 본문에서 usage/rate limit 문구(`workflow.DetectUsageLimit`)를 감지하면 자동 재시도하지 않는다 — 재시도 예산·Requirement 불변, 실패한 그 단계를 `pendingDecision: "usage:{stage}"`로 세션에 저장하고 `[다시 시도]` / `[중단]` 표시. 실행 원문은 `.dev-flow/logs/executions/{실행ID}.log`, 요약은 `.dev-flow/logs/dev-flow-error.log`. 앱을 종료해도 다음 실행 시 같은 선택 UI가 복구되어 해당 단계부터 재실행 (JSON 판정이 있는 Verifier 실패는 오탐 방지로 기존 재시도 경로 유지). **opencode가 출력 없이 멈춘 경우**(opencode 플러그인 대체 체인까지 한도 소진 → 서버는 세션을 실패 처리했지만 `opencode run`은 `waiting for 1 background job`만 남기고 종료하지 않음): 실행 에이전트 `cmd`가 opencode이면 15초마다 opencode DB(2.x `session_v2`·`session_message`, 읽기 전용)를 조회해, 실행 시작(−5초) 이후 생긴 같은 cwd **루트** 세션(하위 에이전트 세션 실패는 무시)의 마지막 기록이 `idle`·`outcome=failed`·한도(`provider.quota|free-limit|rate-limit`/429) 또는 혼잡(503/529)이고 감시 대상 세션 전체에 120초간 새 기록·갱신(`time_updated` — 긴 도구 실행은 행을 갱신만 함)이 없으면 `⚠️ opencode 세션 실패 감지` 로그와 함께 프로세스 그룹을 종료한다. 정규화 문구(`usage limit reached (opencode {type}, status N): …` / `unavailable (code 503) (opencode …)`)를 `AgentDoneMsg.ErrorLog`에 덧붙여 위와 같은 판정(fallbacks 전환 → 없으면 `usage:{stage}` 일시 정지, 혼잡은 crash 경로)을 탄다 — 플러그인이 모델을 바꿔 이어가는 일시 실패는 유예 120초 안에 새 기록이 생겨 무시된다. 무응답 버튼·단계 제한시간보다 감지 사유가 우선하고(감지 후 실행 종료까지 둘 다 멈춤), 종료된 실행은 exit 0이어도 실패로 본다. DB 없음·1.x 형식·조회 오류는 감지 없음으로 두고 에러 로그 `OPENCODE_WATCH`에 실행당 1회만 남긴다 (`mainmodel_opencodewatch.go`, `internal/usage/opencode_watch.go`, 설계 문서 31)
- **ANSI 처리**: 외부 에이전트 출력의 터미널 제어 시퀀스는 자동으로 필터링됨 (internal/agent/agent.go의 `stripHarmfulAnsi()`)
- **Git 동작**: `gitAutoCommit`과 `gitAutoPush`는 독립 설정
  - `gitAutoCommit: false`이면 `gitAutoPush` 설정과 무관하게 push도 실행되지 않음
  - `gitAutoCommit: true, gitAutoPush: false`이면 커밋 후 TUI에서 `[Push to remote]` / `[Skip]` 선택

## 의존성

```
github.com/charmbracelet/bubbletea  # TUI 프레임워크 (Elm Architecture MVU 패턴)
github.com/charmbracelet/lipgloss    # 터미널 스타일링
github.com/charmbracelet/bubbles    # TUI 컴포넌트 (textarea, viewport, spinner, key)
github.com/gen2brain/beeep          # 데스크톱 알림
github.com/creack/pty               # PTY 기반 에이전트 실행 (usePty)
```

## 3단계 파이프라인 상세

### Phase 1 - Architect
Claude Code AI가 JSON 형식의 기획서를 생성합니다.

### HITL 승인
사용자는 생성된 기획서를 검토하고 다음 중 하나를 선택할 수 있습니다:
- **[실행/승인]**: 기획서를 승인하고 Phase 2로 진행
- **[기획수정]**: 기획서를 수정하고 재검토
- **[작업중단]**: 작업을 중단

### Phase 2 - Builder
OpenCode AI가 기획서를 기반으로 실제 코드를 구현합니다.
- **재시도 재진입 표시**: Builder로 되돌아오는 재진입(`AttemptHistory`가 비어 있지 않음)은 마지막 실패 유형(검증 실패 수정/로컬 검증 실패 수정/실행 오류 후 재시도/시간 초과 후 재시도)과 회차를 붙인 `🔁 Phase 2: Builder 재시도 K/N — …` 문구·제목 색(208)으로 첫 구현과 구별한다(예산 소진 뒤 `[다시 시도]` 재진입은 상한 없는 `추가 재시도 K` 표시, 표시만 변경 — Requirement·프롬프트·이벤트·세션 계약은 불변)

### 로컬 사전 검증 (P2-1, 선택)
`preVerify.enabled: true`이고 `commands`가 있으면 Builder가 exit 0으로 끝난 직후 `🔎 로컬 사전 검증 (n/N): {명령}` 로그와 함께 각 명령을 `sh -c`로 순차 실행한다. 전부 통과하면 `preverify_passed` 이벤트를 남기고 Phase 3으로 진입한다. 실패하면 Verifier를 호출하지 않고 명령·exit(또는 시간 초과)·출력 꼬리를 `[로컬 사전 검증 실패 피드백]`으로 Requirement에 넣어 Builder를 재시도하며(`AttemptKindPreVerify`: `로컬 검증 실패`), 예산 소진 시 `[다시 시도]` / `[중단]` 선택 대기로 간다. 원문 출력은 Builder 실행 로그(`.dev-flow/logs/executions/{id}.log`)에 그대로 보존된다. 설정하지 않으면 이 단계는 건너뛴다.

### Phase 3 - Verifier
Claude Code AI가 구현된 코드를 검증합니다.
- 판정은 `ParseVerdict`가 JSON 우선으로 처리: 출력에서 `{"passed", "issues", "fix_requests", "evidence"}` 객체를 찾으면 이를 사용 (접두 텍스트가 붙은 객체도 인식)
- 유효 JSON이 없을 때만 기존 문자열 규칙(어느 라인이든 `VERIFICATION_PASSED` 포함)으로 폴백 (구형 Claude CLI 호환)
- 검증 실패 시 구조화 피드백(이슈/수정 요청/근거)을 Requirement에 추가하여 Builder 재시도 (최대 `MaxRetries`, 원문은 `.dev-flow/logs/executions/{실행ID}.log`에 보존)
- **재시도 이력 요약** (`internal/workflow/attempt_history.go`): 피드백은 직전 것만 남기되, 두 번째 재시도부터 그 이전 시도들을 `[이전 시도 요약 — …]` 섹션(직전 제외 최근 5개 시도, 시도당 이슈 최대 3개·150자, `- 시도 N (검증 실패|실행 오류): …`)으로 피드백 앞에 넣는다. JSON 판정이면 `issues`(없으면 `fix_requests` 첫 항목), 아니면 출력의 마지막 비어 있지 않은 줄을 쓴다. 예산 소진 실패도 Requirement를 재구성(`[검증 버그 리포트 - 시도 N, 재시도 예산 소진]`)·기록해 `[다시 시도]` 직후 Builder가 그 실패를 받는다(정책 거부는 제외), 세션 `attemptHistory`로 보존, 새 작업에서 초기화. 첫 재시도 프롬프트는 기존과 바이트 단위 동일
- 재시도 예산 소진 시 자동 중단하지 않고 `[다시 시도]` / `[중단]` 선택

### 완료
- 기획서 파일이 완료된 이름으로 리네임되고 `{기획서명}_RESULT.json` 검증 결과가 저장됩니다
- Git 동작 시나리오 (커밋 전 변경 파일 검토·민감 파일 경고·명시적 스테이징 포함, 이미 stage된 민감 파일이 있으면 커밋 중단):

  | gitAutoCommit | gitAutoPush | 동작 |
  |---------------|-------------|------|
  | `false` | (상관없음) | Git 작업 없음 |
  | `true` | `true` | 변경 파일 검토 → 승인 시 민감 파일 제외 커밋 → 자동 push (사전 검증 통과 시) |
  | `true` | `false` | 변경 파일 검토 → 승인 시 민감 파일 제외 커밋 → TUI에서 `[Push to remote]` / `[Skip]` 선택 |

  커밋 대상이 0건이면(이미 커밋되었거나 런타임 산출물·민감 파일만 변경됨) 변경 파일 검토를 건너뛰고 push 정책만 따른다 — 업스트림보다 앞선 커밋이 있으면 자동 push 또는 `[Push to remote]` 확인으로, 없으면 바로 완료(앞선 커밋 수 확인 실패 시 경고 한 줄 후 push 생략).

## TUI 조작

- **요구사항 입력**: Enter로 제출, Shift+Enter로 멀티라인 입력
- **슬래시 명령 (Idle 입력창)**: `/exit`·`/quit` 종료(ctrl+c와 같은 정리 경로, 첫 실행 위자드에서도 동작), `/plan`·`/build` 해당 모드로 전환(이미 그 모드면 안내만, `[이어서 구현]` 대기 중 `/plan`은 1회성 BUILD 취소), `/attach` 기획서 첨부(alt+o, BUILD 전용), `/kb` 지식 끄기/켜기(alt+k), `/version` 빌드 버전·마지막 확인(캐시) 결과 로그 표시, `/update` 업데이트 안내(TUI 안에서 직접 교체하지 않고 종료 후 `dev-flow update` 실행 유도 — 실행 중 바이너리 교체·세션 충돌 방지), `/agents` 역할별 CLI 선택(alt+a), `/next` 업무 다음 단계 진행(alt+n), `/works` 업무 목록 열기(d 두 번 완료 처리), `/help` 단축키 안내(alt+h). 대소문자·앞뒤 공백 무시, 입력 전체가 명령과 정확히 같을 때만 처리 — `/api/users 수정`·`/unknown`처럼 그 외 `/` 입력은 요구사항으로 제출. 버튼이 보이는 Idle·실행 중 단계에서는 동작하지 않음(ctrl+c 사용). 명령을 바꾸면 `mainmodel_command.go`의 `slashCommands`와 안내 목록이 함께 바뀜
- **HITL 승인**: Tab으로 버튼 이동, Enter로 선택. 숫자 키 `1`~`9`(10번째부터 영문 `a`~`z`)로 주입된 지식 항목 제외/복귀 토글
- **지식 끄기 (Idle)**: `alt+k`로 이번 작업만 지식 참조(주입)만 끄기/켜기 토글 (요구사항 제출 전). 끈 작업도 완료 시 프로젝트 저장소 적재·Curator는 그대로 실행. 검토 대기 후보가 있으면 Idle 로그 제목에 `📚 검토 대기 N건`(pending+deferred, 공통 저장소) 표시 — 강제하지 않음
- **모드 전환 (Idle)**: `alt+p`로 BUILD/PLAN 전환 (제출 전, 버튼이 없을 때). `[이어서 구현]` 대기 중에는 `alt+p`/`Esc`가 1회성 BUILD를 취소
- **단축키 안내**: `alt+h`로 로그 영역 오른쪽에 현재 화면에서 쓸 수 있는 키 목록을 열고 닫음 (모든 화면, 폭 80칸 미만이면 숨김, 상태는 저장 안 함). 로그 패널 제목 오른쪽에 `alt+h 단축키` 힌트 표시. 키 처리를 바꾸면 `mainmodel_help.go`의 목록도 함께 고칠 것
- **기획서 첨부 (BUILD Idle)**: `alt+o`로 PLAN 기획서 선택 목록 (↑/↓·Enter·Esc, 열려 있는 동안 모달)
- **업무 다음 단계 (Idle)**: `/next`·`alt+n`(버튼이 없을 때). active 업무가 1개이고 planned·중단(재개 가능) 업무가 없으면 바로 다음 단계 Architect를 시작하고(`alt+n`은 입력창 내용을 `[추가 지시]`로 붙이며 `/next`는 입력 전체가 명령이라 추가 지시 없음), 그 외에는 업무 picker(모달)를 연다 — active 업무가 최신순으로 `제목 (K/N 완료)`, 이어서 `── 중단된 업무 ──` 구분선 아래 재개 가능 중단 업무(`제목 (중단됨)` — Enter로 보존 기획서 HITL 재개, `d`는 단계가 없어 안내 한 줄만), 이어서 `── 기획만 된 업무 ──` 구분선 아래 planned 업무(`제목 (기획)`, `/next`가 자동 시작하지 않음). `/works`는 active 업무가 1개여도 항상 목록을 연다(자동 시작 없음). ↑/↓ 선택·Enter 진행(중단 업무는 Architect 없이 보존 기획서로 HITL 재개)·`x` 두 번 업무 종료(`abandoned`, 다른 키는 취소)·`d` 두 번 수동 완료 처리(남은 pending 단계를 `skipped`로 두고 `done`, 다른 키는 취소)·Esc 닫기. 진행 중 업무가 없으면 안내 한 줄. PLAN 모드의 `/next`는 `[이어서 구현]`과 같은 1회성 BUILD. active 업무가 있으면 Idle 로그에 `📌 진행 중 업무: {제목} (K/N 완료) — /next 또는 alt+n으로 K단계 · /works로 완료 처리`(여럿이면 `(외 N건)`)를 표시하고 planned는 포함하지 않으며, 재개 가능 중단 업무가 있으면 별도 줄 `📌 중단된 업무: {제목} (1단계 승인됨) — /works로 이어서 진행`(여럿이면 `(외 N건)`)을 함께 표시한다. 단계가 통과해 커밋/push까지 끝나고 남은 단계가 있으면 `✅ K/N단계 완료` + `다음: …` 로그와 `[다음 단계 진행 (K/N)]` / `[나중에]`(active 유지) / `[업무 완료 처리]`(남은 단계 skipped 후 done) 버튼. `mainmodel_help.go`에 `/next`·`/works`·`alt+n`·picker 키가 포함됨
- **역할별 CLI 선택 (Idle)**: `alt+a`·`/agents`로 2단계 선택 목록 (↑/↓·Enter·Esc, 열려 있는 동안 모달) — 1단계에서 Architect·Planner·Builder·Verifier 중 역할을 고르고(현재 모드가 쓰는 역할은 ● 표시), 2단계에서 CLI(claude·opencode·agy)를 골라 `.dev-flow/config.json`의 `agents.{역할}`에만 저장한다(다른 키 보존, 다음 실행부터 적용). `(현재 설정 유지)`로 저장 없이 나갈 수 있고, 사용자가 직접 쓴 설정은 `{cmd} (사용자 설정)`으로 표시해 덮어쓰지 않는다
- **PLAN 완료 버튼**: `[완료]` / `[이어서 구현 (BUILD)]` — Tab/Enter/마우스 클릭
- **마우스 지원**: 버튼 직접 클릭 가능 (tea.WithMouseCellMotion)
- **로그 필터**: Enter로 필터 적용, Escape로 초기화
- **커밋 검토 (CONFIRM_COMMIT)**: `[커밋 진행]` / `[메시지 수정]` / `[커밋 생략]` — 민감 파일은 스테이징에서 제외. 커밋 대상이 0건이면 이 화면을 띄우지 않고 push 정책에 따라 바로 진행한다. `alt+d`로 전체 diff 보기/닫기(HEAD 기준·커밋 대상만·200KB 상한, Esc로도 닫기). `[메시지 수정]`은 여러 줄 편집(Enter=저장 / `alt+enter`·`ctrl+j`=줄바꿈 / Esc=취소, 공백 저장 시 기본 메시지 복귀) — 수정 메시지는 세션에 저장하지 않고 커밋 실패 후 재시도에도 유지
- **Push 확인 (CONFIRM_PUSH)**: `[Push to remote]` / `[Skip]` — Tab/Enter/마우스 클릭
- **세션 복구 확인**: `[이어서 진행]` / `[초기화하고 새로 시작]` (`[중단]`한 작업은 시작 시 `[이어서 진행]` / `[나중에]`, 롤백 선택 중 종료했으면 `[이어서 진행]` / `[작업 롤백]` / `[변경 유지]`)
- **재시도 예산 소진**: `[다시 시도]` / `[중단]`
- **Builder 사용량 한도**: `[다시 시도]` / `[{에이전트}로 이어서 진행]` / `[중단]` — 가운데 버튼은 Planner 역할의 에이전트로 같은 Builder 단계를 이어받는다(`mainmodel_takeover.go`, 이번 작업에만, 설정 파일 불변). 예산·Requirement·이력·작업 폴더를 그대로 두고, Planner args의 `| tee {filename}`은 기획서를 덮어쓰지 않도록 뺀다(`config.PlanAgentAsBuilder`). 세션 `agentFallback.builder`에는 `-1`(`workflow.TakeoverIndex`)로 저장된다. 이미 한도에 걸린 에이전트와 같은 CLI(둘 다 서로 다른 모델을 명시한 경우는 제외)이거나 설치되어 있지 않으면 버튼을 띄우지 않는다. Architect·Planner·Verifier의 한도 화면은 두 버튼 그대로다
- **작업 롤백 확인 (P1-2)**: `[작업 롤백]` / `[변경 유지]` — Builder가 변경한 작업을 시작 시점으로 되돌리거나 그대로 유지한다 (ctrl+c 또는 중단 시, 체크포인트가 있을 때만 표시)
- **무응답 감지 (P2-2)**: `[계속 대기]` / `[강제 종료 후 재시도]` — 프로세스는 계속 실행 중이며, `[계속 대기]`는 무응답 기준 시각만 갱신하고 `[강제 종료 후 재시도]`는 프로세스 그룹을 종료한 뒤 같은 단계를 재시도한다 (단계 제한시간 초과는 선택 없이 자동 종료)

### `dev-flow clean` 명령

`.dev-flow` 런타임 산출물을 정리한다(`internal/cleancli`, TUI 없음). **기본은 미리보기** — 범주별(실행 로그, 큐레이터 로그, 임시 기획서, raw 덤프, 에러 로그 회전) 개수·용량·삭제할 파일 목록을 출력하고 지우지 않는다.

| 명령 | 동작 |
|------|------|
| `clean` | 미리보기만 출력 (파일 삭제 없음, 종료 코드 0) |
| `clean --yes` | 미리보기에 나온 항목만 실제 삭제하고 `cleanup_applied` 이벤트(trigger=manual) 기록 |
| `clean --older-than 7d` | 이번 실행에 한해 기간 기준을 N일로 덮어쓴다 (실행 로그·임시 기획서, 설정에 저장하지 않음) |
| `clean --all-logs` | KeepRecent로 보호된 최근 실행 로그를 제외한 실행 로그 전체를 대상으로 삼는다 |
| `clean --force` | 다른 dev-flow 실행(세션 PID 생존 판정)이 살아 있어도 삭제를 진행한다 |

- 종료 코드: 0=성공 또는 정리할 것 없음, 1=삭제 실패·살아 있는 실행으로 인한 삭제 거부, 2=사용법 오류(잘못된 플래그·`--older-than` 형식)
- 보존 정책·보호 규칙은 위 `retention` 설정과 동일하다 — `retention.enabled=false`여도 수동 clean은 동작한다(시작 시 자동 정리만 끄는 스위치다)
- 세션(state.json)이 참조하는 파일은 `--yes --force`로도 지우지 않는다

### `dev-flow knowledge` 명령

| 명령 | 동작 |
|------|------|
| `list [--scope project\|global\|all] [--status pending\|approved\|rejected\|deferred]` | 저장된 지식 목록 |
| `add --kind rule\|build_fix [--tags a,b] --title T --body B` | 공통 지식을 승인 상태로 직접 추가 |
| `remove <id>` | 삭제 (전체 ID 또는 8자 이상 고유 접두) |
| `backfill` | `.dev-flow/plans`의 완료 기획서(`AI_PLAN_*.json`)와 PLAN 모드 기획서(`PLAN_*.md`, TEMP 제외), 업무 폴더의 `*/stage*.json`(TEMP·RESULT 제외)·`*/PLAN.md`를 프로젝트 지식으로 적재 |
| `reindex` | 임베딩이 없는 승인 항목 임베딩 (모델 변경 후) |
| `extract <기획서 경로>` | 저장된 Curator 입력으로 후보 재추출 |
| `review` | 공통 후보 검토 TUI |

검토 TUI(`review`)는 공통 저장소의 `pending`/`deferred`와 재검토 기준에 걸린 `approved` 항목을 재검토 → occurrences 많은 순 → 최신순으로 보여준다. 키: `a` 승인(태그 확인 단계) / `e` 수정 후 승인(Tab 필드 이동, `ctrl+s` 저장, `esc` 취소) / `r` 거절 / `d` 보류 / `←/→` 이동 / `q` 종료. 승인 시 임베딩이 켜져 있으면 임베딩하며, 실패해도 승인은 유지된다. 재검토 항목을 (재)승인하면 `suspect_count`가 0으로 초기화되고 `approved_at`이 갱신된다(`Store.ResetSuspect`).

**쓰인 작업·통과 집계** (`rag/outcomes.go`, 공통 저장소의 `verification_outcomes` 표 — 작업 ID·항목 ID당 한 줄): `review`는 `쓰인 작업 N건 · 통과 N건 (실패 없이 통과 N건)`, `list`는 `USED`·`PASS` 열로 보여준다. 대상은 Builder·Verifier 프롬프트에 실제로 들어간 공통 항목이다(HITL 제외 항목·`rag.maxChars`로 빠진 항목은 제외). 검증 통과 시, 그리고 `suspect_count`를 올리는 것과 같은 실패 시점에 `recordRuleOutcome`이 기록한다. 같은 작업을 다시 기록하면 줄을 갱신하므로 재시도·세션 복구로 중복되지 않는다 — 실패 이력은 남고 통과 여부는 마지막 결과를 따른다. 결과 없이 끝난 작업(중단·사용량 한도)은 기록하지 않는다. 기록이 없는 항목은 0이 아니라 "기록 없음"(`-`)이다.

**재검토 기준** (`Store.NeedsReview`, 검색 순위 강등과 `review` 목록이 함께 쓴다): 마지막 승인 이후 `suspect_count`가 3 이상이고, 그 실패가 쓰인 작업의 3분의 1 이상. 조회할 때마다 계산하므로 통과가 늘어 비율이 내려가면 검토 없이 빠진다. 집계 이전 버전에서 쌓인 `suspect_count`(기록 줄이 없는 실패)는 실패한 작업 1건씩으로 분모에도 더한다 — 당시 통과 수를 알 수 없어, 기록이 쌓이기 전까지는 기존처럼 실패 3건만으로 걸린다.