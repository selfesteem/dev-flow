# 다국어(i18n) 정책

공개 저장소 기여자를 위해 dev-flow의 사용자 표시 문자열을 다국어로 분리한다.
이 문서는 **무엇을 번역하고 무엇을 번역하지 않는지**, **언어를 어떻게 결정하는지**,
**새 문자열을 어디에 추가하는지**를 정의한다.

## 언어 결정 순서

`main.go`는 TUI를 띄우기 전에 UI 언어를 한 번 정한다(`internal/i18n`).

1. 설정 `language` 값이 `ko` 또는 `en`이면 그 값이 최우선이다.
2. `DEV_FLOW_LANG` 환경변수 (비어 있지 않으면 사용)
3. `LC_ALL`
4. `LC_MESSAGES`
5. `LANG`

`ko`로 시작하는 값은 한국어, 그 밖의 비어 있지 않은 값은 영어다. 아무 값도 없으면
**영어**가 기본이다(공개 기본값). 설정값이 `auto`(기본값)이거나 비어 있으면 2번부터 따른다.

```json
// .dev-flow/config.json 또는 ~/.config/dev-flow/config.json
{ "language": "auto" }   // auto | ko | en
```

- `language`는 3단계 병합(Default → Global → Local)에서 다른 스칼라 필드와 같이
  **상위 레이어가 명시한 경우에만** 덮어쓴다. 알 수 없는 값은 `auto`로 정규화하고 경고를 남긴다.
- 로케일·`language`와 무관하게 dev-flow는 기본적으로 자식 에이전트 프로세스의
  `LANG`을 `ko_KR.UTF-8`로 강제한다(에이전트 출력 인코딩 계약, `agentLocale: force`).
  `agentLocale: inherit`이면 main.go가 캡처한 원래 `LANG`/`LC_ALL`/`LC_MESSAGES` 중
  실효 로케일이 UTF-8(대소문자 무관)일 때만 강제를 원래 값으로 되돌린다 — UTF-8이
  아니거나 값이 없으면 `force`와 같다. 이 동작은 UI 언어와 별개다.
- 패키지 기본 언어는 `ko`다. `SetLang`을 호출하지 않는 기존 테스트가 한국어
  문자열을 그대로 받도록 하기 위함이다.

## 프롬프트 언어 (`promptLanguage`)와 에이전트 로케일 (`agentLocale`)

에이전트에게 보내는 프롬프트는 사용자 화면 문구가 아니라 **데이터 계약**이므로
UI 카탈로그(`internal/i18n`)와 분리한다. 프롬프트 언어는 별도 옵션
`promptLanguage`가 결정한다.

- `promptLanguage`: `ko`(기본)·`en`. 스칼라 병합 규칙을 따르고 알 수 없는 값은
  `ko`로 정규화한다. UI `language`의 `auto` 해석과 연동하지 않는다 — 프롬프트는
  명시적으로 `en`을 골라야 바뀐다. 기본 ko에서 모든 프롬프트는 기존과 바이트
  단위로 같다(스냅샷 테스트가 고정).
- `en`이면 영문 세트를 쓴다: `internal/workflow/prompts_en.go`(Architect·Planner·
  Builder·Verifier 프롬프트, 첨부 섹션, `StageRequirement`·`ArchitectWorkSection`,
  재시도 피드백 헤더·실행 로그 라벨·`truncatedFeedbackMarker`, `[이전 시도 요약]`
  헤더·시도 유형 라벨, `ExtraInstructionPrefix`), `internal/knowledge`의 Curator
  프롬프트·지식 섹션 머리(`sectionHeaderEn`)·종류 라벨(`kindLabelsEn`).
  `internal/workflow.ExtraInstructionPrefix()`가 `[추가 지시]` 대신
  `[Additional instructions]`를 돌려준다.
- 단계 표기는 ko `전체 N단계 중 K단계`, en `Stage K of N` 두 형식을 쓰며
  `workflow.ParseStageMarker`가 대소문자 무관하게 둘 다 인식한다.
- 데이터 계약은 언어와 무관하게 고정한다: `VERIFICATION_PASSED`, JSON 키
  (`title`/`slug`/`summary`/`tasks`/`next_stages`, `passed`/`issues`/`fix_requests`/
  `evidence`), `# Title` 첫 줄·`<!-- slug: …>` 주석, Curator JSON 스키마
  (`curatorContract`), kind 값(`rule`·`build_fix`), 종류 키 값.
- **지식 적재 제목·중복 판별 키는 ko로 고정한다.** 적재 제목(`workStageTitle`)은
  이미 저장된 지식 항목과의 키 일치로 중복을 판별하므로 프롬프트 언어가 en이어도
  ko 형식(`{제목} — K단계: {단계}`)을 유지해야 한다(`workflow.StageRequirementKo`).
  그래서 `StageRequirement`(프롬프트 언어를 따름)와 `StageRequirementKo`(고정)를
  분리했다.
- `agentLocale`: `force`(기본)·`inherit`. `force`는 자식 에이전트 프로세스의
  `LANG`을 `ko_KR.UTF-8`로 강제한다(현행). `inherit`은 캡처한 원래 로케일이
  UTF-8일 때만 그대로 전달한다 — 결정 함수는 `agent.ChildLocaleEnv` 한곳에 모은다.

## 번역 대상

- TUI 버튼 라벨, 입력창 라벨·힌트·안내 문구
- 단축키 안내 패널(alt+h)의 키 설명과 슬래시 명령 설명
- 슬래시 명령 응답(`/version`, `/update` 등)
- Idle 로그 제목·모드 배지·업데이트 배지
- TUI 로그·상태 메시지(2단계): 파이프라인 안내, 업무 폴더·이어가기·기획서 첨부·지식
  참조·커밋 검토·CLI 선택·대체 전환 안내, 진행 상태 접미어(`Progress.Status`),
  `next_stages` 파싱 경고, HITL 지식 참조 목록(헤더·종류 라벨)
- 서브커맨드 CLI(`knowledge`, `version`, `update`, `clean`)의 사용자 표시 출력
  (3단계 완료 — 키 접두 `clean.`·`update.`·`kbcli.`·`review.`)

## 번역 비대상 (데이터 계약)

다음은 번역하지 않는다. 값이 바뀌면 세션·이벤트·자동화가 깨진다.

- `events.jsonl` 이벤트 이름
- `_RESULT.json` 키
- 세션 `pendingDecision` 값
- 에러 로그 카테고리(`CONFIG`, `UPDATE`, `CLEANUP` 등)
- 에이전트 프롬프트 본문(`internal/workflow/prompts.go` 등)과 파생 문자열(재시도
  피드백 헤더, `StageRequirement`·`ArchitectWorkSection`, 지식 섹션
  `sectionHeader`·`kindLabels`, Curator 프롬프트) — **UI 카탈로그에 넣지 않는다.**
  프롬프트 언어는 `promptLanguage` 옵션이 따로 결정한다(위 "프롬프트 언어").
  같은 종류 라벨의 화면 표시는 별도 경로(`kindLabelDisplay`)로 분리해 번역한다.
- 지식 적재 제목·중복 판별 키 — 저장된 기존 항목과 키가 일치해야 하므로 프롬프트
  언어와 무관하게 ko 형식으로 고정한다(`workflow.StageRequirementKo`).
- `logger.LogError` 본문(파일 전용 진단 로그)

## 카탈로그와 키 규칙

- 카탈로그: `internal/i18n/messages_ko.go`(기준), `internal/i18n/messages_en.go`
- 접근: `i18n.T(key, args...)` — `fmt.Sprintf` 형식 인자를 지원한다.
- 폴백: en에 키가 없으면 ko 값, ko에도 없으면 키 문자열 자체.
- 키 이름: `영역.의미` (`lowerCamelCase` 의미). 예: `button.approve`, `help.attach`,
  `cmd.versionDesc`, `idle.reviewCount`.
- 서브커맨드 CLI 키 접두: `clean.`(`internal/cleancli`), `update.`(`internal/updatecli`),
  `kbcli.`(`internal/knowledgecli`), `review.`(`internal/knowledgecli/review.go`).
  CLI 출력도 같은 `i18n.T` 경로를 쓰며, en 모드에서 대표 경로(사용법 오류·목록·
  버전·렌더링)에 한글이 없는지 각 패키지의 `cli_i18n_test.go`가 검증한다. exit
  코드·이벤트 이름·JSON 키·플래그 이름은 언어와 무관하게 고정이다.
- **새 사용자 표시 문자열은 반드시 ko·en 두 카탈로그에 함께 추가한다.** ko 값은
  기존 화면과 바이트 단위로 같게 유지한다(기존 테스트가 그대로 통과해야 한다).
- `internal/i18n/i18n_test.go`의 `TestCatalogParity`가 ko 키의 en 누락과 포맷 동사
  개수·순서 불일치를 잡는다. 포맷 동사가 있는 문자열은 두 언어의 순서를 맞춘다.
- 패키지 전역 `var`에 `i18n.T(...)` 결과를 저장하지 않는다. 패키지 초기화는
  `SetLang`보다 먼저 실행되므로 기본 언어로 고정된다. 필요하면 함수로 감싸
  호출 시점에 해석한다(`slashCommands()`가 그 예).

## 주석 언어 방침

- 신규 코드 주석은 **영문**으로 작성한다.
- 기존 한글 주석은 동작을 바꾸지 않는 독립 단계에서 패키지 단위로 점진 번역한다.
  우선순위는 패키지 doc·export 식별자 주석 → 핵심 로직 → 나머지.
- 테스트 케이스 이름(`t.Run` 문자열)과 테스트 기대값의 한글은 한국어 카탈로그
  검증용이므로 유지한다.
- 내부 문서(`CLAUDE.md`, `AGENTS.md`, `docs/`)는 한국어를 유지한다(AGENTS.md 끝의
  영문 기여 가이드 섹션은 예외).
- 주석 번역은 주석만 바꾼다: 문자열 리터럴·식별자·빌드 태그·`//go:` 지시어는
  그대로 두고, 주석 안에서 데이터 계약 리터럴(버튼 라벨 `[다시 시도]`, 피드백
  헤더 `[검증 버그 리포트]`, 단계 표기 `전체 N단계 중 K단계` 등)을 인용할 때는
  원문 그대로 둔다.

### 4단계 진행 상황 (2026-12-21)

- **완료**: 전 패키지 패키지 doc 주석 영문화(주석이 없던 rag·internal/agent·
  config·context·layout·logger·model·main은 신규 작성, 나머지는 번역).
  `rag/`, `internal/workflow/`, `internal/agent/`의 테스트 외 주석 전부 번역.
- **남은 패키지**: 루트 `mainmodel*`·`main.go` 본문 주석, `internal/config`,
  `internal/git`, `internal/update`, `internal/housekeeping`, `internal/knowledge`,
  `internal/layout`, `internal/model`, `internal/usage`, `internal/events`,
  `internal/session`, CLI 패키지(`cleancli`·`updatecli`·`knowledgecli`·`version`) —
  같은 규칙으로 이후 작업에서 번역한다.
- **진행률 추적**: `scripts/count-korean-comments.sh`가 테스트 외 Go 파일의
  한글 주석 줄 수를 센다(인용 리터럴 제외, 문자열 리터럴 안의 한글은 세지
  않는다). 사용법:
  ```sh
  scripts/count-korean-comments.sh            # 패키지(디렉터리)별 요약
  scripts/count-korean-comments.sh --total    # 합계만
  scripts/count-korean-comments.sh --files    # 파일별
  ```
  종료 코드는 항상 0이며 CI 게이트가 아니다.
- **작업 전후 수치**: 전체 한글 주석 2,625줄 → 1,829줄(796줄 번역).
  rag 70 → 1, internal/workflow 380 → 23, internal/agent 311 → 3
  (남은 줄은 모두 주석 안에 인용된 데이터 계약 리터럴이다).

## 단계

1. **1단계(완료)**: 메시지 카탈로그 기반, 언어 선택(`language`·`DEV_FLOW_LANG`·로케일),
   TUI 버튼·단축키 안내·슬래시 명령·Idle 제목 영문화
2. **2단계(완료)**: TUI 로그·상태 메시지 전체 영문화 — `mainmodel*.go` 표시 문자열
   (업무·기획서·지식·커밋·CLI 선택·대체 전환), `internal/model`(진행 상태),
   `internal/workflow`(파서 경고), 지식 HITL 목록. 프롬프트 계약 문자열은
   표시 경로와 분리해 그대로 유지했다.
3. **3단계(완료)**: 서브커맨드 CLI(`knowledge`·`version`·`update`·`clean`) 출력
   영문화(키 접두 `clean.`·`update.`·`kbcli.`·`review.`)와 `promptLanguage`
   (`ko`|`en`)·`agentLocale`(`force`|`inherit`) 설정, 영문 프롬프트 세트
   (`prompts_en.go`, Curator·지식 섹션), `workflow.ParseStageMarker`(두 단계 표기)
4. **4단계(완료)**: 소스 주석 영문 번역(패키지 doc 전체 + rag·workflow·agent)과
   기여자 문서(AGENTS.md 영문 기여 가이드, `scripts/count-korean-comments.sh`
   진행률 추적)

## 검증

```sh
gofmt -l .            # 출력 없음
go build ./...
go vet ./...
go test ./...         # ko 카탈로그 동일성 + en 무한글 렌더링 테스트 포함
```

`mainmodel_i18n_scenario_test.go`의 `TestEnglishScenarioNoHangul`이 en 모드에서
Idle·실행 중·크래시 선택·HITL 승인·커밋 검토·push 확인·업무 이어가기(다음 단계 버튼·
`/works` 목록)·사용량 한도 일시 정지·대체 전환·롤백 확인·무응답 선택 화면과 로그
패널·단축키 안내·진행 상태·HITL 지식 목록에 한글이 남지 않는지,
`TestKoreanScenarioDefaultLang`이 기본 ko 모드가 원문을 유지하는지 검증한다.
`internal/knowledge`의 `TestFormatSectionLanguageIndependent`는 프롬프트 섹션
(`FormatSection`)이 ko·en 모드에서 바이트 단위로 같은지(UI 언어 독립) 확인한다.
3단계 추가 검증: `internal/cleancli`·`internal/updatecli`·`internal/knowledgecli`의
`cli_i18n_test.go`(en 무한글·ko 고정·exit 코드 언어 독립),
`internal/workflow/prompts_en_test.go`(en 프롬프트 무한글·계약 토큰·ko 헤더 바이트
고정), `internal/knowledge/prompt_lang_test.go`(Curator·지식 섹션 en·적재 키 ko 고정),
`internal/workflow/stage_marker_test.go`(두 단계 표기).

수동 확인: `DEV_FLOW_LANG=en ./dev-flow`로 Idle 화면 버튼과 alt+h 패널이 영문인지,
설정·로케일 미지정(한국어 로케일)에서 기존 한국어 화면과 같은지 확인한다.
