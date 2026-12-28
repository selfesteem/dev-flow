# dev-flow

[English](README.md) | **한국어**

> **언어 안내:** TUI는 로케일과 `language` 설정(`auto`·`ko`·`en`)에 따라 영어/한국어로 표시됩니다. 아직 번역되지 않은 메시지는 한국어로 나오며, 기본 에이전트 프롬프트는 한국어입니다(`promptLanguage: "en"`으로 영문 프롬프트 선택). 번역 범위는 [docs/i18n-policy.md](docs/i18n-policy.md)를 참고하세요.

기획·구현·검증을 여러 코딩 CLI에 나눠 맡기고, 검증에서 나온 규칙은 직접 승인한 것만 다른 프로젝트에도 적용하는 터미널 도구.

Architect(Claude Code) → 사람 승인(HITL) → Builder(OpenCode) → Verifier(Claude Code) 순서로 요구사항 입력부터 구현, 검증, Git 커밋까지 진행한다. 검증에 실패하면 지적 사항을 정리해 Builder를 다시 실행한다. (로컬 테스트를 먼저 돌리거나 Git 체크포인트로 작업 전 상태로 되돌릴 수도 있다)

코드 없이 Markdown 기획서만 만드는 **PLAN 모드**와, 큰 작업을 단계로 나눠 이어가는 **업무 폴더**를 지원한다.

### 승인한 규칙만 다른 프로젝트에 적용

작업을 재시도했거나 검증에서 지적이 나오면, Curator가 백그라운드에서 작업 기록을 읽고 다른 프로젝트에도 쓸 만한 규칙을 제안한다. 빌드 오류를 해결한 방법도 함께 제안하며, 아래 내용은 둘 다에 해당한다.

- **승인해야 적용된다.** 제안된 규칙은 `dev-flow knowledge review`에서 승인·수정·보류·거절한다. 승인하기 전에는 어느 프로젝트에도 쓰이지 않고, 거절한 규칙은 같은 제목으로 다시 제안돼도 저장되지 않는다.
- **무엇이 쓰이는지 미리 볼 수 있다.** 기획 승인 화면에 그때까지 불러온 규칙과 이력이 번호로 표시되고, 맞지 않는 항목은 구현 전에 뺄 수 있다.
- **실패가 쌓인 규칙은 다시 검토한다.** 규칙이 쓰인 작업 중 3건 이상에서 검증이 실패했고 그 수가 쓰인 작업의 3분의 1 이상이면, 그 규칙은 검색 순위가 내려가고 검토 목록에 다시 나온다. 검토 화면에는 그 규칙이 쓰인 작업 수와 그중 검증을 통과한 작업 수가 함께 표시된다.

같은 프로젝트의 지난 기획·결과·수정 이력은 승인 없이 자동으로 참고한다. 이 이력과 승인한 규칙을 합쳐 **지식**이라고 부른다. `alt+k`를 누르면 이번 작업에서만 지식을 쓰지 않는다. 자세한 내용은 [지식(RAG)](#지식rag) 참조.

### 역할에 맞는 요금제 사용

dev-flow는 API를 토큰 단가로 쓰는 대신 **정액 요금제**(구독)로 코딩 에이전트를 쓰는 사람을 위한 도구다 (Claude 구독, OpenCode로 쓰는 GLM Coding Plan 등).

- **기획·검증** (Architect, Verifier): 호출이 짧고 판단이 중요하다. 기본값은 Claude Code다.
- **구현** (Builder): 파일을 읽고 고치고 빌드하느라 토큰을 가장 많이 쓴다. 기본값은 OpenCode이고, 보통 GLM 같은 별도 요금제를 연결한다.
- **한도에 걸렸을 때**: 역할에 `fallbacks`를 설정해 두면 같은 단계를 다음 CLI로 다시 실행한다.

`alt+a`나 `/agents`에서 역할마다 Claude Code·OpenCode·Antigravity 중 하나를 고를 수 있고, 다른 CLI는 설정 파일로 연결한다. Claude Code와 OpenCode를 쓴 역할의 토큰 사용량은 작업마다 `_RESULT.json`에 남는다 ([완료](#완료) 참조).

---

## ⚠️ 실행 전에 읽을 것

- **기본 설정은 에이전트 권한 확인을 끈다.** 기본 Claude Code 명령은 `--dangerously-skip-permissions`, 기본 OpenCode Builder는 `--auto`로 실행된다. 에이전트가 작업 디렉터리에서 **묻지 않고** 파일을 읽고·쓰고·지우고 셸 명령을 실행할 수 있다는 뜻이다. 변경을 잃어도 되는 저장소(가능하면 컨테이너·VM·일회용 체크아웃)에서 실행하고 작업은 커밋해 두자. 설정에서 이 플래그를 뺄 수 있지만 그러면 에이전트가 권한 확인에서 멈춘다 ([설정](#설정) 참조).
- **dev-flow는 모델 API를 직접 호출하지 않는다.** 공식 CLI(`claude`, `opencode`, 선택적으로 `agy`)를 자식 프로세스로 실행하고 각 CLI에 이미 로그인된 계정을 그대로 쓴다. 각 도구의 이용 약관 준수는 사용자 책임이다.
- **headless 실행도 요금제 한도를 쓴다.** dev-flow는 Claude Code를 headless(`claude --print`)로 실행한다. Claude 요금제로 로그인했다면 현재 `claude -p` 사용량은 구독 한도에서 차감되고, Console API 키로 실행하면 그 조직에 과금된다 ([Anthropic 도움말: Agent SDK와 `claude -p`](https://support.claude.com/en/articles/15036540-use-the-clau) — 2026년 초 발표된 별도 programmatic 예산은 보류된 상태이니 최신 규칙은 문서에서 확인). OpenCode·Antigravity와 그 뒤의 요금제는 각자의 한도와 약관을 따른다.
- **자동 커밋/푸시는 선택.** `gitAutoCommit`이 켜져 있으면 검증 후 변경 파일 목록을 검토한 뒤 커밋한다(`.env`·키 같은 민감 파일 제외). `gitAutoPush`는 기본 꺼짐.

---

## 파이프라인 흐름

```
┌─────────────────┐    ┌──────────┐    ┌─────────────────┐    ┌──────────────┐    ┌─────────────────┐    ┌──────────┐
│  Phase 1        │    │          │    │  Phase 2        │    │              │    │  Phase 3        │    │          │
│  Architect      │───▶│  HITL    │───▶│  Builder        │───▶│  피드백 루프 │───▶│  Verifier       │───▶│  완료    │
│  (기획서 생성)   │    │  승인    │    │  (코드 구현)    │    │ (최대 N회)   │    │  (검증)         │    │          │
└─────────────────┘    └──────────┘    └─────────────────┘    └──────────────┘    └─────────────────┘    └──────────┘
        │                                      │                                            │
        ▼                                      ▼                                            ▼
  Claude Code AI                      OpenCode AI                              Claude Code AI
   claude --print...                    usePty:true                  JSON 판정 우선 + VERIFICATION_PASSED 폴백
```

- **로컬 사전 검증** (선택, `preVerify`): Builder가 끝나면 Verifier(유료 LLM) 호출 전에 `go test`·`go vet` 같은 로컬 명령을 먼저 실행한다. 실패 시 Verifier를 건너뛰고 exit 코드·출력 꼬리를 피드백으로 Builder를 즉시 재시도한다
- **피드백 루프**: Verifier 실패 시 직전 실패 결과를 피드백으로 구성해 Builder 재시도 (최대 `maxRetries` 회, 초과 시 [다시 시도]/[중단] 선택). 두 번째 재시도부터는 그 이전 시도들의 이슈를 `[이전 시도 요약]`으로 함께 넣어 고친 문제를 다시 깨뜨리지 않게 한다
- **지식 주입**: 요구사항 제출 시 과거 기획·결과·실패 해결과 승인된 공통 규칙을 검색해 Architect/Builder/Verifier 프롬프트에 덧붙인다 — 아래 [지식(RAG)](#지식rag) 참조
- **사용량 한도·대체 에이전트**: 에이전트가 사용량 한도나 서버 혼잡(503·overloaded)에 걸리면, 그 역할에 `fallbacks`가 설정돼 있을 때 다음 대체 에이전트로 같은 단계를 자동 재실행한다 (한도 전환은 작업 끝까지 유지, 혼잡 전환은 그 실행에만). 대체가 없거나 모두 소진하면 자동 재시도하지 않고 그 단계를 세션에 보존한 뒤 `[다시 시도]` / `[중단]`을 표시한다 (앱을 재시작해도 복구). 멈춘 단계가 Builder이면 `[{에이전트}로 이어서 진행]`도 나온다 — Planner에 설정한 에이전트(기본 Claude Code)가 바뀐 파일과 재시도 예산을 그대로 두고 그 단계를 이어받으며, 전환은 이번 작업에만 적용된다. 그 에이전트도 같은 한도에 걸렸거나 설치되어 있지 않으면 버튼은 나오지 않는다
- **멈춘 단계부터 이어가기**: 기획을 승인한 뒤 Builder나 Verifier에서 멈춘 작업은 창을 닫거나 `ctrl+c`·`[중단]`으로 끝내도, 다시 켜서 `[이어서 진행]`을 고르면 기획 없이 그 단계부터 시작한다. Builder가 바꾼 파일은 그대로 둔다. `[중단]`한 작업은 `/works`에서도 이어갈 수 있다
- **작업 범위·단계 분할**: Architect는 한 번의 구현을 tasks 3~4개·코드 약 1,000줄 이내로 제한하고(조사·점검·문서 작업은 직접 판정할 대상 약 30개·읽을 자료 약 20만 자 기준), 큰 요구사항은 첫 단계만 구현하고 나머지는 다음 단계로 남긴다 — 아래 [업무 폴더와 다음 단계](#업무-폴더와-다음-단계) 참조
- **출력 계약** (Stage5): Architect 기획서는 최소 스키마 검증을 통과해야 HITL로 진행하며, Verifier는 JSON 판정을 우선하고 구형 문자열 방식(`VERIFICATION_PASSED`)은 폴백으로 통과 처리된다 — 아래 [출력 계약](#출력-계약-stage5) 참조

---

## 사전 요구사항

- **Go**: 1.24.2 이상 (`go.mod` 기준, 단일 바이너리 컴파일)
- **claude CLI**: Claude Code CLI 설치 필요
- **opencode CLI**: OpenCode CLI 설치 필요
- **agy CLI** (선택사항): Antigravity CLI — 역할별 프리셋이 내장되어 있어 `alt+a`로 고를 수 있다. 그 밖의 CLI도 설정으로 연결 가능
- **OS**: Linux·macOS (Windows도 빌드되지만 프로세스 그룹 종료는 동작하지 않음)
- **임베딩 서버** (선택사항): OpenAI 호환 `/embeddings` 엔드포인트(예: Ollama `bge-m3`). 없으면 키워드 검색만 사용
- SQLite는 순수 Go 구현(modernc)이라 CGO·별도 설치가 필요 없다

---

## 설치 및 실행

### 방법 1: install.sh (권장)

```bash
git clone https://github.com/selfesteem/dev-flow.git
cd dev-flow

./install.sh                       # 빌드 후 /usr/local/bin/dev-flow 설치 (필요 시 sudo)
./install.sh --test                # 테스트 통과 후 설치
PREFIX=$HOME/.local ./install.sh   # $PREFIX/bin 에 설치 (sudo 불필요)
./install.sh --uninstall           # 제거

dev-flow                           # 작업할 프로젝트 디렉터리에서 실행
```

### 방법 2: 직접 빌드 / 실행

```bash
go build -o dev-flow && ./dev-flow   # 단일 바이너리 빌드 후 실행
go run .                             # 빌드 없이 실행
```

### 런타임 산출물 정리

```bash
dev-flow clean                     # 미리보기만 (삭제 안 함)
dev-flow clean --yes               # 미리보기에 나온 항목 삭제
dev-flow clean --older-than 7d     # 이번 실행만 기간 기준을 7일로
dev-flow clean --all-logs          # 최근 보호분을 뺀 실행 로그 전체 대상
dev-flow clean --force             # 다른 dev-flow 실행이 살아 있어도 진행
```

오래된 실행 로그·고아 TEMP 기획서·`*.raw.txt`를 정리하고 에러 로그를 회전한다. 세션이 참조하는 파일, git 추적 파일, 설정·지식 DB·완료 기획서는 어떤 옵션에서도 지우지 않는다. TUI 시작 시에도 하루 한 번 백그라운드로 자동 정리한다(`retention.onStartup`, `DEV_FLOW_NO_CLEANUP=1`로 끔). 종료 코드: `0` 성공·정리할 것 없음 · `1` 삭제 실패·실행 중인 dev-flow로 거부 · `2` 사용법 오류.

### 지식 관리 서브커맨드

```bash
dev-flow knowledge list            # 저장된 지식 목록
dev-flow knowledge review          # Curator가 제안한 공통 지식 후보 검토 TUI
```

전체 명령은 [지식(RAG)](#지식rag) 참조.

### 버전 확인 및 자체 업데이트

```bash
dev-flow version             # 빌드 커밋·시각·소스 경로와 마지막 확인 결과
dev-flow version --check     # 캐시를 무시하고 원격 최신 버전 즉시 확인
dev-flow update --check      # 확인만 (적용하지 않음)
dev-flow update              # 확인 후 y/N 승인하면 적용
dev-flow update --yes        # 확인 프롬프트 생략
dev-flow update --channel release   # GitHub Release 에셋으로 교체 (릴리스가 게시된 뒤)
```

**종료 코드**: `0` 최신/성공 · `10` 업데이트 있음(`--check`) · `1` 오류 · `2` 사용법 오류.

동작 방식:
- **commit 채널(기본)**: `git ls-remote`로 원격 `main` HEAD와 로컬 빌드 커밋을 비교한다. 적용은 소스 저장소(설정 `update.sourceDir`, 없으면 빌드 시 주입 경로)에서 dirty·브랜치·fast-forward 가능 여부를 검사한 뒤 `git merge --ff-only` + `./install.sh`로 재빌드한다. 안전 검사 하나라도 실패하면 아무것도 바꾸지 않는다.
- **release 채널**: `v*` 태그를 push하면 `.github/workflows/release.yml`이 linux/darwin(amd64·arm64) 에셋을 올린다. 아직 게시된 릴리스는 없다. 적용 시 `releases/latest`에서 `dev-flow_{GOOS}_{GOARCH}.tar.gz`와 `checksums.txt`를 받아 SHA256을 검증한 뒤 실행 파일을 원자적으로 교체한다(기존 파일은 `.old`로 백업, 실패 시 롤백).
- **시작 시 자동 확인**: TUI 시작과 함께 백그라운드에서 확인해 새 버전이 있으면 Idle 로그와 제목에 배지를 표시한다(24시간 캐시, `DEV_FLOW_NO_UPDATE_CHECK=1`으로 끌 수 있음). 확인 실패는 에러 로그만 남기고 TUI를 막지 않는다.
- **비공개 저장소 인증**: 기본 채널은 사용자 git 자격 증명(credential helper)을 그대로 쓰고 `GIT_TERMINAL_PROMPT=0`으로 프롬프트 대기를 막는다. GitHub API(release 채널)는 `GITHUB_TOKEN` / `GH_TOKEN` / `gh auth token` 순서로 토큰을 찾는다.
- 모듈 경로는 원격 URL과 일치하지만 아직 버전 태그가 없어 `go install github.com/selfesteem/dev-flow@latest`는 첫 태그가 생긴 뒤 사용할 수 있다. 그 전에는 소스 재빌드/릴리스 에셋 방식만 지원한다.

---

## TUI 조작 (키보드 & 마우스)

`alt+h`로 로그 영역 오른쪽에 **현재 화면에서 쓸 수 있는 단축키 목록**을 열고 닫을 수 있다 (터미널 폭 80칸 미만이면 숨김).

### 일반 모드 (요구사항 입력)
- **Enter**: 요구사항 제출 및 파이프라인 시작
- **Shift+Enter**: 멀티라인 입력 (textarea)
- **alt+p**: BUILD / PLAN 모드 전환 (`.dev-flow/mode`에 저장되어 재시작 후에도 유지)
- **alt+k**: 이번 작업만 지식 참조(주입) 끄기/켜기
- **alt+o** (BUILD 전용): PLAN 기획서(업무 폴더의 `PLAN.md`·기존 `PLAN_*.md`) 첨부 목록 열기 — ↑/↓ 선택, Enter 첨부, Esc 닫기
- **alt+n**: 진행 중 업무의 다음 단계 시작 (입력창 내용은 `[추가 지시]`로 붙음) — [업무 폴더와 다음 단계](#업무-폴더와-다음-단계) 참조
- **alt+a**: 역할별 CLI 선택 (Architect·Planner·Builder·Verifier → claude·opencode·agy). `.dev-flow/config.json`의 `agents.{역할}`에만 저장되어 다음 실행부터 적용, 직접 쓴 설정은 덮어쓰지 않음
- **alt+h**: 단축키 안내 패널 열기/닫기
- **Ctrl+C**: 애플리케이션 종료
- **Ctrl+\\**: 마우스 텍스트 선택 모드 토글

#### 슬래시 명령 (입력창)
입력창에 아래 명령을 **그대로** 입력하고 Enter. 대소문자·앞뒤 공백은 무시한다.

| 명령 | 동작 |
|---|---|
| `/exit`, `/quit` | 종료 (Ctrl+C와 같음, 첫 실행 위자드에서도 동작) |
| `/plan`, `/build` | 해당 모드로 전환 (이미 그 모드면 안내만) |
| `/attach` | 기획서 첨부 목록 (alt+o, BUILD 전용) |
| `/next` | 진행 중 업무의 다음 단계 진행 (alt+n) |
| `/works` | 업무 목록 열기 — d 두 번 완료 처리 (진행 중 업무가 1개여도 자동 시작하지 않음) |
| `/agents` | 역할별 CLI 선택 (alt+a) |
| `/kb` | 이번 작업 지식 끄기/켜기 (alt+k) |
| `/version` | 현재 버전·마지막 업데이트 확인 결과 로그 표시 |
| `/update` | 업데이트 안내 — 종료 후 `dev-flow update` 실행 유도 |
| `/help` | 단축키 안내 열기/닫기 (alt+h) |

입력 전체가 명령과 정확히 같을 때만 명령으로 처리한다. `/api/users 응답 포맷 수정`처럼 `/`로 시작하는 그 외 입력은 요구사항으로 제출된다. 에이전트 실행 중·버튼 화면에는 입력창이 없으므로 Ctrl+C로 종료한다.

### HITL 모드 (Human-in-the-Loop 승인)
기획서 생성 완료 후 나타나는 버튼들 간 탐색:
- **Tab / Shift+Tab**: 버튼 간 이동 (실행/승인 → 기획수정 → 작업중단)
- **Enter**: 현재 포커스된 버튼 선택
- **실행/승인**: 기획서 승인하고 Phase 2 진행 (PLAN 모드에서는 `[승인]` — 저장만 함)
- **기획수정**: 기획서를 수정하고 재검토
- **작업중단**: 작업을 중단
- **1~9, a~z**: 주입된 지식 항목(번호 표시)을 제외/복귀 토글
- **마우스 클릭**: 버튼 직접 클릭으로 선택 가능

### 로그 필터 모드
- **Enter**: 필터 키워드 적용
- **Escape**: 필터 초기화

### 커밋 검토 모드 (CONFIRM_COMMIT)
`gitAutoCommit: true` 설정 시 검증 통과 후 커밋 직전에 나타남:
- 변경 파일 목록, `--stat` 변경 요약, 민감 파일(`.env`, 키 파일 등) 경고가 로그에 표시됨
- **[커밋 진행]**: 민감 파일을 제외한 변경 파일만 명시적 스테이징 후 커밋
- **[메시지 수정]**: 커밋 메시지를 여러 줄로 편집 (Enter=저장 / `alt+enter`·`ctrl+j`=줄바꿈 / Esc=취소). 수정 메시지는 커밋 실패 재시도에도 유지되며 세션에는 저장되지 않음
- **[커밋 생략]**: 커밋 없이 대기 화면으로 복귀
- **alt+d**: 실제 커밋 대상의 전체 diff 보기/닫기 (HEAD 기준, 민감 파일 제외, 200KB 상한, Esc로도 닫기)

### Push 확인 모드 (CONFIRM_PUSH)
커밋 완료 후 나타남 (`gitAutoPush: false` 설정 시):
- **[Push to remote]**: 원격 저장소에 push 실행 (실행 전 origin/브랜치/upstream 사전 검증)
- **[Skip]**: push 없이 완료

### 기타 확인 버튼
- **세션 복구**: `[이어서 진행]` / `[초기화하고 새로 시작]`
- **재시도 예산 소진·사용량 한도**: `[다시 시도]` / `[중단]` (Builder가 사용량 한도로 멈추면 `[{에이전트}로 이어서 진행]` 추가)
- **PLAN 완료**: `[완료]` / `[이어서 구현 (BUILD)]`
- **업무 단계 완료** (남은 단계가 있을 때): `[다음 단계 진행 (K/N)]` / `[나중에]` / `[업무 완료 처리]` — `[나중에]`는 업무를 active로 둔 채 대기로 돌아가고, `[업무 완료 처리]`는 남은 단계를 `skipped`로 기록하고 업무를 완료로 마감 (외부에서 다 끝낸 경우)
- **작업 롤백 (P1-2)**: `[작업 롤백]` / `[변경 유지]` (중단 시. `ctrl+c`로 끝낼 때 `[변경 유지]`를 고르면 다음 실행에서 멈춘 단계부터 이어갈 수 있다)
- **무응답 감지 (P2-2)**: `[계속 대기]` / `[강제 종료 후 재시도]`

버튼 조작: **Tab** 이동 / **Enter** 선택 / 마우스 클릭

### 포커스 관리
- 포커스는 자동으로 상황에 맞게 전환됩니다
  - 요구사항 입력시 → 텍스트 입력창
  - HITL 승인시 → 첫 번째 버튼 (실행/승인)
  - 필터 입력시 → 필터 입력창

---

## 설정

설정은 3단계로 병합됩니다 (순서: Default → Global → Local):
1. **Default**: `internal/config/config.go`의 `DefaultConfig()`
2. **Global**: `~/.config/dev-flow/config.json` (전역 설정)
3. **Local**: 프로젝트 루트의 `.dev-flow/config.json` (프로젝트별 설정, 구 `dev-flow.config.json`은 시작 시 자동 이동)

나중에 로드된 설정이 우선순위를 가집니다.

### 설정 예시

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
      "args": ["--print", "--dangerously-skip-permissions", "{prompt}", "|", "tee", "{filename}"],
      "promptInput": "stdin"
    },
    "builder": {
      "name": "OpenCode",
      "cmd": "opencode",
      "args": ["run", "--agent", "build", "--auto", "{prompt}", "-f", "{filename}"],
      "usePty": true
    },
    "verifier": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "--dangerously-skip-permissions", "{prompt}"]
    },
    "planner": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "--model", "opus", "--dangerously-skip-permissions", "{prompt}", "|", "tee", "{filename}"]
    },
    "curator": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "{prompt}"]
    }
  },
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
  }
}
```

**참고**:
- 스칼라 필드는 상위 레이어에 명시된 값만 덮어쓴다. `agents`는 키(architect/builder/verifier/planner/curator) 안에서 **필드 단위**로 병합되어 상위 레이어가 쓴 필드(name/cmd/args/usePty/promptInput/fallbacks)만 바뀐다 (예외: 사용자 레이어에서 `promptInput`을 한 번도 쓰지 않으면 기본 `stdin`을 상속하지 않고 `arg`). `rag`도 필드 단위로 병합된다.
- 권한 우회를 끄려면 args에서 `--dangerously-skip-permissions`·`--auto`를 지운다. 에이전트가 권한 확인에서 멈추므로 각 CLI의 허용 목록 설정과 함께 쓰는 편이 좋다.
- `fallbacks`(에이전트별): 사용량 한도·서버 혼잡일 때 순서대로 쓸 대체 에이전트 목록. 항목 형식은 에이전트 설정과 같고, `[]`이면 대체를 끈다. curator는 대상이 아니다. 예: `"verifier": { …, "fallbacks": [ { "name": "OpenCode", "cmd": "opencode", "args": ["run", "--auto", "{prompt}"] } ] }`
- `retention`: 런타임 산출물 보존 정책 (기본 켜짐 — 실행 로그 30일·200개·200MB 초과분, 최근 20개는 항상 보존, TEMP 기획서 14일, 에러 로그 5MB에서 회전). 각 수치 0은 그 기준 끔. 아래 `dev-flow clean`과 같은 규칙
- `gitAutoCommit: false`이면 `gitAutoPush` 설정과 무관하게 push도 실행되지 않습니다.
- `usePty: true` 시 Builder는 pseudo-terminal 환경에서 실행됩니다 (OpenCode 권장).
- `planner`는 PLAN 모드 기획서 작성, `curator`는 검증 통과 후 공통 지식 후보 추출에 쓰인다 (Curator는 텍스트만 읽으므로 권한 우회 플래그 없음).
- `promptInput`은 에이전트별 프롬프트 전달 방식(`arg` 기본 / `stdin` / `file`)이다. claude 계열 기본 에이전트는 `stdin`이고, `arg` 모드에서 32KB를 넘으면 임시 파일로 자동 폴백한다 (`stdin` + `usePty: true` 조합은 거부됨).
- `preVerify`·`checkpoint`·`timeouts`도 필드 단위로 병합되며 미설정 시 기존 동작과 같다. `preVerify`는 Builder 뒤의 로컬 검증 게이트(기본 꺼짐), `checkpoint`는 작업 롤백용 스냅샷(기본 켜짐, Git 저장소가 아니면 비활성), `timeouts`는 무응답 감지와 단계별 제한시간(기본 꺼짐)이다.
- `update`는 GitHub 최신 버전 확인·자체 업데이트 설정이다(필드 단위 병합). `sourceDir`은 commit 채널 적용에 쓸 소스 저장소 경로(빈 값이면 빌드 시 주입 경로), `channel`은 `commit`(기본) 또는 `release`, 0 이하 interval/timeout과 알 수 없는 channel은 기본값으로 정규화된다.
- `language`·`promptLanguage`·`agentLocale`: UI 언어(`auto`·`ko`·`en`), 에이전트 프롬프트 언어(`ko` 기본·`en` — UI 언어와 독립), 자식 에이전트 로케일(`force` 기본 — `LANG=ko_KR.UTF-8` 강제 / `inherit` — 원래 로케일이 UTF-8일 때만 그대로 전달).
- `rag` 설정은 [지식(RAG)](#지식rag) 참조.

### API 설명

- `InitGlobalConfig()`: 전역 설정 파일(`~/.config/dev-flow/config.json`)을 `DefaultConfig()` 내용으로 **생성** (이미 있으면 에러)
- `InitLocalConfig()`: 현재 디렉터리에 `.dev-flow/config.json` 최소 템플릿을 **생성** (이미 있으면 에러)
- 설정 로드 자체는 실행 시 3단계 병합으로 자동 수행된다

---

## 출력 계약 (Stage5)

Architect/Verifier의 출력을 문자열 매칭에만 의존하지 않도록 최소 계약을
두고, 기존 CLI 출력은 하위 호환 폴백으로 유지한다.

### Architect 기획서 최소 스키마

HITL 진입 전 `internal/agent/ValidatePlan`이 기획서(TEMP 파일)를 검증한다:

1. 최상위가 JSON 객체일 것 (코드펜스 ``` 래핑은 관용으로 제거)
2. `title`이 비어 있지 않은 문자열일 것
3. `tasks` / `implementation_steps` 중 하나가 1개 이상 항목을 가진 배열일 것

- 검증 실패 시: **원문을 `.dev-flow/plans/{같은이름}.raw.txt`로 반드시 보존**하고 오류를
  표시한 뒤 Architect를 재시도한다(스키마 오류 피드백 첨부). 보존 파일은
  진단물이므로 git 추적/자동 커밋 대상에서 제외된다(`.gitignore` + 커밋 필터).
- 재시도 예산 소진 시: 중단하지 않고 HITL로 진입해 `[기획수정]`으로 직접
  수정하도록 안내한다.
- 검증 성공 시: HITL 화면에 `title`/`summary` 미리보기를 표시한다.

### Verifier 구조화 판정 (JSON 우선 · 문자열 폴백)

`internal/agent/ParseVerdict`가 Verifier 출력을 판정한다:

1. 출력을 **뒤부터 탐색하며 `{` 위치마다 JSON 객체 후보** `{"passed": bool, "issues": [], "fix_requests": [], "evidence": ""}`로 파싱을 시도하고, 마지막 유효 객체를 사용한다. 라인 시작뿐 아니라 `판정: {...`처럼 **접두 텍스트가 붙은 객체도 인식**한다.
2. JSON에 `passed` 필드가 없거나 타입이 다르면 그 후보는 무시되고(불완전 JSON),
   기존 규칙으로 폴백한다: 어느 라인이든 `VERIFICATION_PASSED` 포함 시 통과
   (구형 Claude CLI 호환).
3. JSON 판정과 문자열이 충돌하면 **JSON 판정이 우선**한다 (본문에
   `VERIFICATION_PASSED`가 언급됐어도 `passed=false`면 실패).
4. JSON 판정 실패 시 Builder 재시도 피드백은 전체 출력 대신 구조화된
   항목(이슈/수정 요청/근거)으로 구성된다. 전체 원문 실행 로그는
   `.dev-flow/logs/executions/{실행ID}.log`에 보존된다.

## 파이프라인 상세

### Phase 1 - Architect
Claude Code AI가 JSON 형식의 기획서를 생성합니다.

**실행 명령어:**
```bash
claude --print --dangerously-skip-permissions "{prompt}" | tee {filename}
```

- `{prompt}`: 사용자가 입력한 요구사항
- `{filename}`: 기획서 저장 파일명 (예: `.dev-flow/plans/20260602_e3b51a6_TEMP/stage1_TEMP.json`)
- `tee` 명령어(args의 `| tee {filename}`)는 어댑터에서 `CommandSpec.OutputFile`로 전환되어 Go 엔진 레벨에서 기획서를 파일에 직접 저장하면서 동시에 화면에 출력하고 에이전트 종료 코드를 보존합니다(P0-1)

### HITL 승인
사용자는 생성된 기획서를 검토하고 다음 중 하나를 선택할 수 있습니다:
- **[실행/승인]**: 기획서를 승인하고 Phase 2로 진행
- **[기획수정]**: 기획서를 수정하고 재검토
- **[작업중단]**: 작업을 중단

### Phase 2 - Builder
OpenCode AI가 기획서를 기반으로 실제 코드를 구현합니다.

**실행 명령어:**
```bash
opencode run --agent build --auto "{prompt}" -f {filename}
```

- `{prompt}`: 기획서 내용을 포함한 프롬프트
- `{filename}`: 기획서 파일 경로
- `-f` 플래그로 기획서 파일을 명시적으로 전달
- `usePty: true` 설정 시 pseudo-terminal 환경에서 실행
- `--agent build`로 opencode 기본 build 에이전트를 지정하고, 프롬프트로 리뷰/검증 서브에이전트를 호출하지 말라고 지시한다 (독립 검증은 Verifier 담당)

### 로컬 사전 검증 (P2-1, 선택)
`preVerify.enabled: true`이고 `commands`가 있으면 Builder 완료 직후 Verifier 호출 전에 설정한 명령을 `sh -c`로 순차 실행합니다. 설정하지 않으면 이 단계는 건너뜁니다.

```bash
go test ./...
go vet ./...
```

- 전부 exit 0이면 그대로 Phase 3 검증으로 진행하고 `preverify_passed` 이벤트를 남깁니다
- 하나라도 실패하거나 시간 초과(`timeoutSeconds`, 기본 60초)되면 **Verifier를 호출하지 않고** 명령·exit 코드·출력 꼬리(`maxFeedbackBytes`, 기본 8000자)를 피드백으로 Builder를 즉시 재시도합니다. 예산 소진 시 `[다시 시도]` / `[중단]` 선택
- 원문 출력은 Builder 실행 로그인 `.dev-flow/logs/executions/{실행ID}.log`에 그대로 보존됩니다

### Phase 3 - Verifier
Claude Code AI가 구현된 코드를 검증합니다.

**실행 명령어:**
```bash
claude --print --dangerously-skip-permissions "{prompt}"
```

- **성공 기준**: `ParseVerdict`가 출력에서 찾은 JSON 판정의 `passed: true` (유효 JSON이 없으면 어느 라인이든 `VERIFICATION_PASSED` 포함 시 통과 — 폴백) — [출력 계약](#출력-계약-stage5) 참조
- **실패 처리**: 직전 실패 피드백(JSON 판정이면 이슈/수정 요청/근거)으로 Requirement를 재구성하여 Builder 재시도 (최대 `maxRetries` 회, 소진 시 `[다시 시도]` / `[중단]` 선택)
- **재시도 이력 요약**: 두 번째 재시도부터 직전을 제외한 최근 5개 시도의 이슈(시도당 최대 3개·150자)를 `[이전 시도 요약]` 섹션으로 피드백 앞에 넣는다
- **Curator**: 검증 통과 직후 백그라운드로 공통 지식 후보(`pending`)를 추출한다. 실패해도 경고 한 줄 후 계속 진행

### 완료
- 1단계가 통과하면 업무 폴더가 `{YYYYMMDD}_{slug}/`로 확정되고(충돌 시 `_2`…), 단계 기획서는 `stage{K}.json`, 판정·시도 횟수·실행 로그 경로는 `stage{K}_RESULT.json`에 저장됩니다 (업무 폴더를 만들지 못한 경우의 평면 `AI_PLAN_{YYYYMMDD}_{slug}.json` 흐름과 기존 파일은 그대로 동작)
- `_RESULT.json`의 `usage`에 역할별(Architect·Builder·Verifier) 토큰 사용량(입력·출력·캐시 읽기/쓰기·추론·API 호출 수·서브에이전트 세션 수·모델)이 기록되고, 로그에 `📊 토큰 사용량: architect(claude) 12k · builder(opencode) 6.6M · …` 한 줄이 표시됩니다. dev-flow는 에이전트 출력을 텍스트로만 받으므로 `claude`와 `opencode`가 로컬에 남기는 기록(`~/.claude/projects/…`, `~/.local/share/opencode/opencode.db`)을 각 실행의 시작~종료 시간과 작업 디렉터리로 걸러 합산하며, 그 밖의 CLI(agy 등)는 `notes`에 미지원으로 표시됩니다. 같은 디렉터리에서 같은 CLI를 동시에 따로 쓰면 그 사용량도 함께 집계됩니다

  **실측 예시** (한 PHP 프로젝트의 작업 1건, 검증 2회 만에 통과)

  | 역할 | CLI (모델) | 전체 | 캐시 읽기 제외 |
  |---|---|---:|---:|
  | Architect | claude (Opus 5.5) | 0.58M | 95k |
  | Builder | opencode (GLM-5.4) | 8.57M | 470k |
  | Verifier | claude (Sonnet 5.6) | 1.67M | 221k |

  같은 프로젝트에서 같은 Builder를 쓴 작업 5건의 Builder 비중은 전체 토큰의 79~95%였습니다(캐시 읽기를 빼면 60~84%). 전체 토큰은 대부분 캐시 읽기이고, 토큰 수는 요금제 한도 차감량과 다릅니다. 작업과 모델에 따라 수치는 크게 달라집니다. 역할마다 하는 일이 다르므로 CLI 간 비교 자료는 아닙니다.

  집계에 나오지 않는 것:

  - **중단한 작업**: 사용량은 검증을 통과할 때만 기록되므로, 중단한 작업의 사용량은 어느 결과 파일에도 남지 않습니다
  - **CLI별 내역**: 작업 도중 한 역할의 CLI가 바뀌면(대체 에이전트, `[{에이전트}로 이어서 진행]`) `cli`가 `opencode+claude`처럼 표시되고 토큰은 합계만 남습니다
  - **PLAN 모드**: 결과 파일이 없어 기록되지 않습니다

- 완료된 작업은 프로젝트 지식 저장소에 자동 적재됩니다
- Git 동작 시나리오 (`gitAutoCommit: true`이면 커밋 전 변경 파일 검토 단계가 표시되고, 민감 파일(`.env`, `.env.*`, 키 파일 등)은 검토 목록에 경고 후 커밋 스테이징에서 제외됨. 신규 디렉터리도 파일 단위로 검사함. 이미 stage해둔 사용자 변경은 보존되며, **stage된 민감 파일이 있으면 커밋이 중단**되고 안내 메시지로 unstage를 요청함. 커밋 실패 시 검토 버튼이 복구되어 재시도·생략 가능):

  | gitAutoCommit | gitAutoPush | 동작 |
  |---------------|-------------|------|
  | `false` | (상관없음) | Git 작업 없음 |
  | `true` | `true` | 변경 파일 검토 → 승인 시 민감 파일 제외 커밋 → 자동 push (사전 검증 통과 시) |
  | `true` | `false` | 변경 파일 검토 → 승인 시 민감 파일 제외 커밋 → TUI에서 `[Push to remote]` / `[Skip]` 선택 |

---

## PLAN 모드 (기획 전용)

Idle에서 `alt+p`로 전환한다. 제목에 `[PLAN]`(분홍)/`[BUILD]`(초록)이 표시된다.

1. **Planner**(`agents.planner`, 기본 `claude --model opus`)가 업무 폴더 `.dev-flow/plans/{YYYYMMDD}_{hash}_TEMP/PLAN_TEMP.md`에 Markdown 기획서를 작성한다 (코드는 수정하지 않음)
2. 최소 검증(비어 있지 않음, `# ` 제목 줄 존재) 후 HITL: `[승인]` / `[기획수정]` / `[작업중단]`
3. 승인 시 `PLAN.md`로 리네임하고 업무 폴더를 `{YYYYMMDD}_{slug}/`로 확정(`work.json` 상태 `planned`) → 프로젝트 지식에 적재 → (`gitAutoCommit`이면) `PLAN.md`와 `work.json`만 `docs: …` 메시지로 커밋. **Builder·Verifier는 실행하지 않는다**
4. 완료 후 `[완료]` / `[이어서 구현 (BUILD)]` 선택

### PLAN → BUILD 연결

- **`[이어서 구현 (BUILD)]`**: 방금 저장한 기획서를 첨부하고 같은 업무의 1단계를 이번 작업 하나만 BUILD로 실행한다. 요구사항을 비워두고 Enter를 누르면 첨부 기획서를 그대로 구현한다. `Esc`/`alt+p`로 취소
- **`alt+o`** (BUILD Idle): 저장된 기획서 중 하나를 골라 첨부한다. 업무 폴더의 `PLAN.md`를 고르면 그 업무를 이어가고, 기존 평면 `PLAN_*.md`를 고르면 새 업무 폴더에 복사해 시작한다(원본 유지)
- 첨부한 순간의 내용이 세션에 스냅샷으로 저장되며(최대 100,000바이트), Architect 프롬프트에 원문 전체가 들어간다. 완료 시 `_RESULT.json`에 `source_plan`이 기록된다

---

## 업무 폴더와 다음 단계

요구사항 하나(또는 PLAN 기획서 하나)가 **업무** 하나다. 업무마다 `.dev-flow/plans/` 아래에 폴더가 생긴다.

```
.dev-flow/plans/20261214_login_rework/
├── work.json            # 제목·원래 요구사항·상태(planned→active→done/abandoned, 수동 완료 시 남은 단계는 skipped)·단계 목록
├── PLAN.md              # PLAN 모드로 시작했거나 기획서를 첨부했을 때만
├── stage1.json          # 단계별 Architect 기획서
├── stage1_RESULT.json   # 단계별 검증 결과·토큰 사용량
└── stage2.json …
```

- 요구사항이 크면 Architect가 첫 단계만 `tasks`에 넣고 나머지를 `next_stages`로 남긴다. **1단계가 검증을 통과하면** 그 목록이 `work.json`에 고정된다 (단계가 하나면 이어가기 UI 없음)
- 단계가 끝나 커밋/push까지 마치면 `✅ K/N단계 완료` 로그와 `[다음 단계 진행 (K/N)]` / `[나중에]` / `[업무 완료 처리]` 버튼이 나온다. `[나중에]`를 눌러도 업무는 열린 채로 남는다
- 나중에 Idle에서 `/next` 또는 `alt+n`으로 다음 단계를 시작한다. 진행 중 업무가 하나뿐이면 바로 시작하고, 여럿이거나 기획만 된 업무가 있으면 목록(↑/↓·Enter, `x` 두 번으로 업무 종료, `d` 두 번으로 완료 처리, Esc 닫기)이 열린다. `/works`는 진행 중 업무가 하나뿐이어도 항상 이 목록을 연다(자동 시작 없음). 진행 중 업무가 있으면 Idle 로그에 `📌 진행 중 업무: … · /works로 완료 처리`가 표시된다
- **외부에서 이미 다 끝낸 업무**는 목록에서 `d` 두 번, 또는 단계 완료 화면의 `[업무 완료 처리]` 버튼으로 완료 처리한다 — 남은 단계는 `skipped`로 기록되고 업무는 `done`이 되어 더 이상 다음 단계 알림이 뜨지 않는다 (이미 통과한 단계 기록은 그대로 유지)
- 단계마다 기존 HITL(`[실행/승인]`/`[기획수정]`/`[작업중단]`)을 그대로 거치며, 여러 단계를 자동으로 연속 실행하지 않는다. 단계를 중단·롤백하면 그 단계만 대기 상태로 돌아가고, 이어갈 때는 승인된 기획서로 멈춘 단계(롤백했으면 승인 화면)부터 시작한다. 재시도 대기 중 중단하면 Architect 비정상 종료·사용량 초과로 실패한 단계의 `stage{K}_TEMP.json`·`.raw.txt`는 정리된다(이어가기가 다시 생성하므로)
- 확정 전 폴더는 `{YYYYMMDD}_{hash7}_TEMP/`이며 이어가기 목록에 나오지 않는다. 다른 요구사항을 재제출하면 버려진 TEMP 폴더는 정리된다

---

## 지식(RAG)

과거 작업에서 쌓인 지식을 검색해 에이전트 프롬프트에 덧붙인다.

| 저장소 | 경로 | 내용 |
|---|---|---|
| 프로젝트 | `.dev-flow/knowledge.db` | 완료 작업의 기획(`plan`)·결과(`result`)·실패 해결(`failure_fix`) — 자동 적재 |
| 공통 | `~/.config/dev-flow/knowledge.db` | 규칙(`rule`)·빌드 해결(`build_fix`) — Curator 후보를 **승인한 것만** 주입 |

- **주입 시점**: Architect/Planner(프로젝트 plan·result 최대 3 + 공통 rule·build_fix 최대 5), Builder 재시도(failure_fix·build_fix 추가), Verifier(공통 rule 최대 5)
- **검색**: SQLite FTS5 키워드 검색이 기본이고, `rag.embedding.enabled: true`면 임베딩과 하이브리드 점수를 쓴다. 임베딩 서버가 응답하지 않으면 그 작업 동안 키워드 검색으로 대체
- **제어**: `alt+k`로 이번 작업만 주입 끄기, HITL에서 항목별 제외. 검색 결과가 없으면 프롬프트는 기존과 동일
- **실패 내성**: DB 열기·임베딩·Curator 실패는 경고 한 줄과 에러 로그만 남기고 파이프라인을 계속 진행
- **설정**: `rag.enabled`(전체 끄기), `rag.minScore`(검색 하한, 기본 0.3), `rag.maxChars`(주입 섹션 글자 수 상한, 기본 4000), `rag.embedding.*`

### `dev-flow knowledge` 명령

| 명령 | 동작 |
|------|------|
| `list [--scope project\|global\|all] [--status pending\|approved\|rejected\|deferred]` | 저장된 지식 목록 |
| `add --kind rule\|build_fix [--tags a,b] --title T --body B` | 공통 지식을 승인 상태로 직접 추가 |
| `remove <id>` | 삭제 (전체 ID 또는 8자 이상 고유 접두) |
| `backfill` | `.dev-flow/plans`의 완료 기획서(`AI_PLAN_*.json`, `PLAN_*.md`)와 업무 폴더의 `*/stage*.json`·`*/PLAN.md`(TEMP·RESULT 제외)를 프로젝트 지식으로 적재 |
| `reindex` | 임베딩이 없는 승인 항목 임베딩 (모델 변경 후) |
| `extract <기획서 경로>` | 저장된 Curator 입력으로 후보 재추출 |
| `review` | 공통 후보 검토 TUI (`a` 승인 / `e` 수정 후 승인 / `r` 거절 / `d` 보류 / `←/→` 이동 / `q` 종료) |

`review` 화면과 `list`의 `USED`·`PASS` 열은 공통 지식이 쓰인 작업 수와 그중 검증을 통과한 작업 수다.

- 작업 하나는 재시도 횟수와 상관없이 한 번만 센다. 재시도 끝에 통과해도 통과로 세고, `review`에는 실패 없이 통과한 수도 따로 표시한다. 로컬 사전 검증에서 걸려 다시 돌린 것은 실패로 보지 않는다(재검토 기준과 같음).
- 기획 승인 화면에서 뺀 항목, 검증 결과가 나오기 전에 중단한 작업, 사용량 한도로 멈춰 결과가 없는 작업은 세지 않는다.
- 재검토 기준은 마지막 승인 이후의 작업으로 따진다. 이후 통과한 작업이 늘어 실패가 3분의 1보다 적어지면 검토하지 않아도 목록에서 빠지고 검색 순위도 돌아온다.
- 이 기능이 들어가기 전 버전에서 한 작업은 기록이 없어 세지 않는다. 기록이 없으면 `0`이 아니라 `-`(`review`에서는 "쓰인 기록 없음")로 표시한다. 그때의 실패 횟수는 남아 있으므로, 재검토 기준에서는 실패한 작업으로 계산한다.

Idle 화면 제목에 `📚 검토 대기 N건`이 보이면 `dev-flow knowledge review`로 검토할 수 있다.

---

## 아키텍처

계층 구조 (Stage3 책임 분리): **mainmodel**은 tea.Msg 디스패치와 UI 갱신 전용 — 파이프라인 판정은 **workflow**, 세션 저장은 **session**, 에이전트 실행은 **agent(어댑터+엔진)**, Git 작업은 **git**이 담당한다.

```
dev-flow/
├── main.go                  # 진입점, bubbletea 앱 초기화 (`knowledge`·`version`·`update`·`clean` 서브커맨드 분기, 시작 시 버전 확인·자동 정리)
├── mainmodel.go             # MainModel 구조체, Init/Update/View (Msg 디스패치·UI 전용)
├── mainmodel_plan.go        # PLAN 모드 흐름·기획서 첨부(alt+o)·이어서 구현
├── mainmodel_commit.go      # 커밋 검토 UI — --stat·alt+d diff 토글·[메시지 수정] 편집
├── mainmodel_knowledge.go   # 지식 검색·주입·적재·Curator 호출
├── mainmodel_help.go        # 단축키 안내 패널(alt+h) 내용
├── mainmodel_command.go     # 입력창 슬래시 명령(/exit·/plan·/next·/agents 등)
├── mainmodel_work.go        # 업무 폴더·다음 단계 이어가기(/next·alt+n·업무 목록)
├── mainmodel_agents.go      # 역할별 CLI 선택(/agents·alt+a)
├── mainmodel_fallback.go    # 대체 에이전트 전환(fallbacks)
├── mainmodel_takeover.go    # Builder 한도 시 Planner 에이전트로 이어서 진행
├── mainmodel_usage.go       # 역할별 토큰 사용량 기록
├── install.sh               # 빌드 후 설치/제거 (ldflags로 버전 정보 주입)
├── internal/
│   ├── version/             # 빌드 버전 정보 — ldflags 주입, 없으면 buildinfo(vcs) 폴백 (T1)
│   ├── update/              # GitHub 최신 버전 확인·자체 업데이트 (T3~T7)
│   │   ├── check.go         # GitRemoteChecker(ls-remote)·GitHubAPIChecker·RunCheck
│   │   ├── cache.go         # 확인 결과 캐시(~/.config/dev-flow/update-check.json)
│   │   ├── apply_source.go  # commit 채널 적용 — 검증·ff-only 병합·install.sh
│   │   └── apply_release.go # release 채널 적용 — 에셋 다운로드·SHA256·원자적 교체
│   ├── updatecli/           # `dev-flow version` / `dev-flow update` 서브커맨드 (T5)
│   ├── usage/               # 역할별 토큰 사용량 집계 (claude·opencode 로컬 기록)
│   ├── housekeeping/        # 런타임 산출물 정리 엔진 (보존 정책·보호 규칙)
│   ├── cleancli/            # `dev-flow clean` 서브커맨드
│   ├── model/
│   │   ├── state.go         # Stage enum
│   │   ├── progress.go      # 실행 중 경과·무출력 추적 + StallDue/Exceeded (P2-2)
│   │   └── messages.go      # tea.Msg 타입 정의
│   ├── workflow/            # 파이프라인 순수 도메인 (I/O·프로세스·TUI 의존성 없음)
│   │   ├── workflow.go      # Engine(단일 출처)·Decision·전이표·피드백 생성
│   │   ├── mode.go          # BUILD/PLAN 모드·첨부 기획서 스냅샷
│   │   ├── domain.go        # Task/Step/Execution 도메인 모델 (세션 v2 직렬화)
│   │   ├── retry.go         # 재시도 정책 (FailureKind·조건부 Builder 재시도)
│   │   ├── attempt_history.go # 재시도 이력 요약
│   │   ├── work.go          # 업무 모델(work.json)·단계 목록·진행률
│   │   ├── usage_limit.go   # 사용량 한도·서버 혼잡 감지
│   │   ├── fallback.go      # 대체 에이전트 전환 상태
│   │   ├── knowledge.go     # 작업 단위 지식 주입 상태
│   │   ├── wizard.go        # 위자드 답변 파싱·커밋 메시지 생성
│   │   └── prompts.go       # 에이전트 프롬프트 (requirement 파라미터화, 스냅샷 테스트 고정)
│   ├── session/
│   │   └── session.go       # 세션 저장소 — JSON 원자적 쓰기·v2 스키마·생존 검증
│   ├── events/
│   │   ├── events.go        # JSONL 싱크 .dev-flow/logs/events.jsonl (민감값 제거·크기 회전)
│   │   └── linesink.go      # 실행 로그 라인 싱크 (원본/정제 라인 병행 기록)
│   ├── agent/
│   │   ├── agent.go         # 실행 엔진 (Execute/RunAgentContext, 파이프 드레인 후 Wait)
│   │   ├── adapter.go       # AgentAdapter/GenericAdapter·CommandSpec·AgentResult
│   │   ├── capture.go       # 백그라운드 1회 실행 (Curator용)
│   │   ├── workdir.go       # 업무 폴더 생성·확정 리네임·work.json 읽기/쓰기
│   │   ├── planfile.go      # 기획서 최종 파일명·_RESULT.json 저장
│   │   ├── plandoc.go       # PLAN 모드 Markdown 기획서 처리
│   │   ├── linesink.go      # 실행 라인 싱크 (.dev-flow/logs/executions/{id}.log + 화면용 정제)
│   │   ├── plan_schema.go   # Architect 기획서 최소 스키마 검증 (ValidatePlan)
│   │   ├── preverify.go     # 로컬 사전 검증 RunPreVerify (P2-1)
│   │   ├── verdict.go       # Verifier 구조화 판정 (ParseVerdict)
│   │   ├── process_unix.go  # 프로세스 그룹 종료 (Unix)
│   │   └── process_windows.go # Windows no-op 폴백
│   ├── config/
│   │   ├── config.go        # 설정 로드 (3단계 병합)·preVerify/timeouts 정규화·RAG
│   │   ├── presets.go       # 역할별 CLI 프리셋(claude·opencode·agy)·로컬 에이전트 저장
│   │   └── session.go       # session.Repository 하위호환 래퍼 (Deprecated)
│   ├── knowledge/           # 지식 저장소 열기·검색·프롬프트 섹션·적재·Curator·스택 감지
│   ├── knowledgecli/        # `dev-flow knowledge` 서브커맨드·검토 TUI
│   ├── git/
│   │   ├── git.go           # status 파싱·민감 감지·명시적 스테이징·push 사전 검증
│   │   ├── checkpoint.go    # 작업 시작 시점 스냅샷·인덱스 복원·선택적 롤백 (P1-2, 옵션 B)
│   │   ├── commit.go        # 커밋 검토·실행 (민감 제외·staged 재검사·런타임 산출물 자동 제외)
│   │   └── diff.go          # 커밋 대상 diff·--stat 계산 (HEAD 기준, index 불변, 200KB 상한)
│   ├── context/
│   │   └── context.go       # Git/프로젝트 컨텍스트 수집
│   ├── layout/
│   │   ├── layout.go        # 패널 레이아웃
│   │   ├── logpanel.go      # 로그 뷰포트 (viewport)
│   │   ├── inputpanel.go    # 입력 폼·버튼 그룹
│   │   ├── picker.go        # 첨부 기획서 선택 목록
│   │   └── helppanel.go     # 단축키 안내 패널
│   └── logger/
│       └── logger.go        # 에러 로깅 (.dev-flow/logs/dev-flow-error.log)
├── rag/                     # SQLite(modernc) 지식 저장소·FTS5 키워드 검색·OpenAI 호환 임베딩·하이브리드 점수
└── .dev-flow/               # dev-flow 런타임 루트 (사용자 프로젝트의 logs/·plans/와 충돌 방지)
    ├── plans/               # 업무 폴더({날짜}_{slug}/: work.json·PLAN.md·stage{K}.json·stage{K}_RESULT.json) — 커밋 대상. 기존 평면 AI_PLAN_*.json·PLAN_*.md도 읽힘. *.raw.txt·TEMP는 git 제외
    ├── logs/                # dev-flow-error.log · events.jsonl · executions/ · curator/
    ├── sessions/            # 중단한 작업의 멈춘 단계 저장
    ├── mode                 # 저장된 실행 모드 (build/plan)
    ├── state.json           # 세션 상태 (구 .dev-flow-state.json — 시작 시 자동 이동)
    ├── knowledge.db         # 프로젝트 지식 저장소 (커밋 제외)
    └── config.json          # 프로젝트별 설정 (구 dev-flow.config.json — 시작 시 자동 이동)
```

---

## 기술 스택

- **언어**: Go 1.24.2+
- **TUI 프레임워크**: [github.com/charmbracelet/bubbletea](https://github.com/charmbracelet/bubbletea)
- **스타일**: [github.com/charmbracelet/lipgloss](https://github.com/charmbracelet/lipgloss)
- **UI 컴포넌트**: [github.com/charmbracelet/bubbles](https://github.com/charmbracelet/bubbles)
  - `textarea`: 사용자 입력 (멀티라인, 히스토리)
  - `viewport`: 에이전트 로그 스크롤 패널
  - `spinner`: 에이전트 실행 중 스피너
  - `key`: 키바인딩 관리
- **알림**: [github.com/gen2brain/beeep](https://github.com/gen2brain/beeep)
- **ANSI 처리**: 자체 구현 stripHarmfulAnsi (외부 라이브러리 불필요)
- **PTY**: [github.com/creack/pty](https://github.com/creack/pty) (`usePty: true` 에이전트 실행용, Builder 기본)
- **줄바꿈**: [github.com/muesli/reflow](https://github.com/muesli/reflow) (로그 패널 word wrap)
- **SQLite**: [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) (순수 Go, FTS5 — 지식 저장소)

---

## 기대 효과

| 항목 | Node.js (이전) | Go (현재) |
|---|---|---|
| 마우스 트래킹 오염 | 패치로 억제 중 | 구조적으로 불가능 |
| 외부 프로세스 스트리밍 | 단일 스레드 | goroutine, 채널 기반 |
| UI 반응형 레이아웃 | 고정 그리드 | 터미널 크기 자동 대응 |
| 터미널 크기 변경 | 미지원 | 완전 지원 |
| 배포 | `npm link` + Node.js 필수 | 단일 바이너리 복사만으로 |
| 유지보수성 | blessed/blessed-contrib 방치 | bubbletea 생태계 활발 |

---

## 주의사항

- **단일 바이너리**: `go build -o dev-flow`로 의존성 없는 실행 파일 생성
- **터미널 크기 변경**: 패널이 자동으로 재계산됨
- **로케일 강제 설정**: 한국어 출력을 위해 `LANG=ko_KR.UTF-8` 강제 설정됨
- **Git 미초기화 디렉토리**: Git 저장소가 아닌 경로에서 실행 시 `gitAutoCommit`이 자동으로 비활성화됨
- **Architect/Planner 비정상 종료**: 에이전트가 exit≠0으로 끝나면(사용량 한도 제외) 자동 재시도 없이 에러 내용과 `[다시 시도]` / `[중단]`을 표시한다(재시작 후에도 복구). 명령이 설치되지 않은 경우처럼 실행 자체가 실패하면 원인을 보여주고 즉시 중단
- **세션 복구**: 비정상 종료 시 `.dev-flow/state.json`이 남아 있으면 재실행 시 자동으로 이어 실행하지 않고 `[이어서 진행]` / `[초기화하고 새로 시작]` 확인 버튼을 표시한다(중복 실행 방지). Linux에서는 기록된 PID로 이전 프로세스 생존 여부를 검증해 경고를 표시함. 초기화하려면 세션 파일을 삭제하거나 버튼으로 폐기
- **ANSI 필터링**: 외부 에이전트(claude, opencode) 출력의 터미널 제어 시퀀스를 자동으로 필터링하여 TUI 오염 방지
- **구조화 이벤트 [Stage4]**: 파이프라인 전환점이 `.dev-flow/logs/events.jsonl`에 JSONL로 기록된다(민감값은 Write 시점에 제거, 10MB 크기 회전). 에이전트 실행 원문은 `.dev-flow/logs/executions/{실행ID}.log`에 보존
- **지식 저장소**: 프로젝트 `.dev-flow/knowledge.db`, 공통 `~/.config/dev-flow/knowledge.db` (SQLite WAL). 자동 커밋 대상에서 제외됨
- **진행 상태 표시**: 실행 중 하단에 경과 시간·마지막 출력 이후 시간·PID를 표시하고, 30초간 출력이 없으면 `⏳ 진행 중` 라인을 남김
- **Claude 진행 상황**: `claude --print`는 끝날 때 최종 답만 출력하므로, 화면에 보이는 단계(Architect·Planner·Builder·Verifier)에서는 dev-flow가 실행 시점에 `--output-format stream-json --verbose --include-partial-messages`를 붙여 이벤트를 받고 `📖 읽기 …`, `📝 수정 …`, `💻 실행 …`과 Claude의 설명을 한 줄씩 보여준다. 설정 파일은 바꾸지 않으므로 예전 설정에도 그대로 적용된다. 기획서 파일·검증 판정·한도 감지에는 최종 답만 쓰고, 실행 로그에는 화면에 나온 줄이 남는다(이벤트 JSON은 저장하지 않음). 이 옵션을 모르는 버전이면 예전 방식으로 한 번 다시 실행한다. args에 `--output-format`을 직접 넣으면 건드리지 않으며, 진행 줄을 끄려면 `"--output-format", "text"`를 넣으면 된다. 이름이 `claude`가 아닌 명령과 다른 명령으로 파이프한 설정은 대상이 아니다
- **무응답·제한시간 (P2-2)**: `timeouts.stallSeconds`가 설정되면 무응답 시 `[계속 대기]` / `[강제 종료 후 재시도]` 버튼이 뜨고 **프로세스는 선택 전까지 계속 실행**된다. `timeouts.stages` 초과 시에는 확인 없이 프로세스 그룹을 종료한 뒤 같은 단계를 재시도한다 (긴 명령을 실행하는 동안에는 정상이어도 조용할 수 있어 감지 즉시 SIGTERM하지 않는다). Claude 단계에서는 화면에 줄이 없어도 이벤트가 오는 동안은 무응답으로 보지 않는다
- **체크포인트·롤백 (P1-2)**: `checkpoint.enabled`(기본 `true`)면 Builder 시작 전 스냅샷을 남겨 작업 중단 시 `[작업 롤백]` / `[변경 유지]`를 묻는다. Git 저장소가 아니면 자동 비활성

---

## 라이선스

[MIT License](LICENSE)

Copyright (c) 2026 dev-flow contributors

---

## 기여

이슈와 Pull Request를 환영합니다. 큰 변경은 먼저 이슈로 논의해 주세요. 제출 전에 `go test ./...`와 `go vet ./...`를 실행해 주세요.
