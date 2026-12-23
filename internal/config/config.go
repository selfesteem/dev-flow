// Package config loads dev-flow settings with a three-step merge
// (Default → Global → Local) and normalizes preVerify/timeouts.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/selfesteem/dev-flow/internal/version"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// dev-flow 런타임 산출물은 모두 프로젝트 루트의 DataDir(.dev-flow/) 아래에 둔다.
// 사용자 프로젝트에 이미 있는 logs/, plans/ 등과 충돌하지 않게 하기 위함이다.
// 경로 구분자는 '/'로 고정한다(git status 경로·Windows 모두 호환).
const (
	DataDir     = ".dev-flow"
	PlansDir    = DataDir + "/plans"
	LogsDir     = DataDir + "/logs"
	SessionsDir = DataDir + "/sessions"
	// RAGFile은 RAG 저장소 영속화 파일이다(rag/options.go 기본값과 동일).
	RAGFile = DataDir + "/rag.json"
	// LocalConfigFile은 프로젝트별 설정 파일이다(구 루트 dev-flow.config.json).
	LocalConfigFile = DataDir + "/config.json"
	// ModeFile은 마지막으로 선택한 실행 모드(build/plan)를 저장한다.
	ModeFile = DataDir + "/mode"
)

// 레거시(루트 직하) 런타임 파일 — MigrateLegacyFiles가 DataDir로 옮긴다.
const (
	legacyStateFile       = ".dev-flow-state.json"
	legacyRAGFile         = ".dev-flow-rag.json"
	legacyLocalConfigFile = "dev-flow.config.json"
)

// 프롬프트 전달 방식(P0-2). 값은 "arg"|"stdin"|"file"이며 빈 값은 "arg"로 취급한다.
const (
	PromptInputArg   = "arg"   // 단일 인자로 전달(기본 — 32KB 초과 시 file로 자동 폴백)
	PromptInputStdin = "stdin" // 표준 입력으로 주입(claude --print는 프롬프트 인자가 없으면 stdin을 읽음)
	PromptInputFile  = "file"  // 임시 파일 경로 참조 문구로 전달
)

// UI 언어 설정 값. auto는 로케일·환경변수를 따른다(i18n.Resolve).
const (
	LanguageAuto = "auto"
	LanguageKo   = "ko"
	LanguageEn   = "en"
)

// 에이전트 프롬프트 언어·자식 프로세스 로케일 정책 값(3단계 i18n).
const (
	// PromptLanguageKo·PromptLanguageEn은 promptLanguage 값이다(기본 ko).
	// UI language의 auto 해석과 연동하지 않는다 — 명시적으로 en을 골라야만
	// 영문 프롬프트를 쓴다.
	PromptLanguageKo = "ko"
	PromptLanguageEn = "en"
	// AgentLocaleForce·AgentLocaleInherit은 agentLocale 값이다(기본 force).
	// force는 LANG=ko_KR.UTF-8 강제(현행 동작), inherit은 사용자 원래 로케일이
	// UTF-8일 때만 자식 프로세스에 물려준다.
	AgentLocaleForce   = "force"
	AgentLocaleInherit = "inherit"
)

type AgentConfig struct {
	Name   string   `json:"name"`
	Cmd    string   `json:"cmd"`
	Args   []string `json:"args"`
	UsePty bool     `json:"usePty"`
	// PromptInput은 프롬프트 전달 방식이다(P0-2, "arg"|"stdin"|"file", 빈 값="arg").
	PromptInput string `json:"promptInput,omitempty"`
	// Fallbacks는 사용량 한도(429)·서버 혼잡(503) 시 차례로 전환할 대체 에이전트다.
	// 항목 형식은 에이전트 설정과 같으며 항목 안의 fallbacks(중첩)는 무시된다.
	Fallbacks []AgentConfig `json:"fallbacks,omitempty"`
}

// CandidateCount는 원래 설정을 포함한 후보 수(1 + len(Fallbacks))다.
func (a AgentConfig) CandidateCount() int {
	return 1 + len(a.Fallbacks)
}

// Candidate는 i번째 후보를 반환한다. 0은 원래 설정(Fallbacks 제외), 1..N은
// Fallbacks[i-1]이며 범위 밖이면 ok=false다.
func (a AgentConfig) Candidate(i int) (AgentConfig, bool) {
	if i == 0 {
		a.Fallbacks = nil
		return a, true
	}
	if i < 0 || i > len(a.Fallbacks) {
		return AgentConfig{}, false
	}
	return a.Fallbacks[i-1], true
}

// fallbackNeedsFilename은 결과를 {filename} 파일로 남겨야 하는 역할이다
// (Architect/Planner는 산출물을 m.wf.Filename에서 읽는다).
var fallbackNeedsFilename = map[string]bool{"architect": true, "planner": true}

// NormalizeAgentFallbacks는 role 에이전트의 fallbacks 항목을 정리한다:
// 중첩 fallbacks 제거, cmd 빈 항목·stdin+usePty 항목·({filename}이 필요한 역할에서)
// {filename}이 없는 항목 제외. 제외·수정마다 경고 문구 한 줄을 돌려준다.
func NormalizeAgentFallbacks(role string, a AgentConfig) (AgentConfig, []string) {
	if len(a.Fallbacks) == 0 {
		return a, nil
	}
	var warns []string
	kept := make([]AgentConfig, 0, len(a.Fallbacks))
	for i, f := range a.Fallbacks {
		prefix := fmt.Sprintf("agents.%s.fallbacks[%d]: ", role, i)
		if f.Cmd == "" {
			warns = append(warns, prefix+"cmd가 비어 있어 제외")
			continue
		}
		if f.PromptInput == PromptInputStdin && f.UsePty {
			warns = append(warns, prefix+"promptInput stdin과 usePty는 함께 쓸 수 없어 제외")
			continue
		}
		if fallbackNeedsFilename[role] && !argsHaveFilename(f.Args) {
			warns = append(warns, prefix+"{filename} 인자가 없어 결과 파일을 남길 수 없으므로 제외")
			continue
		}
		if f.Fallbacks != nil {
			warns = append(warns, prefix+"중첩 fallbacks는 지원하지 않아 무시")
			f.Fallbacks = nil
		}
		kept = append(kept, f)
	}
	a.Fallbacks = kept
	if len(kept) == 0 {
		a.Fallbacks = nil
	}
	return a, warns
}

func argsHaveFilename(args []string) bool {
	for _, arg := range args {
		if strings.Contains(arg, "{filename}") {
			return true
		}
	}
	return false
}

// PartialAgentConfig represents agent config with pointer fields for merge detection
// nil values indicate "not set" - allowing lower layers to be preserved
type PartialAgentConfig struct {
	Name        *string   `json:"name"`
	Cmd         *string   `json:"cmd"`
	Args        *[]string `json:"args"`
	UsePty      *bool     `json:"usePty"`
	PromptInput *string   `json:"promptInput"`
	// Fallbacks는 명시하면 목록 통째 교체, 생략(nil)하면 하위 레이어 값을 상속한다.
	Fallbacks *[]AgentConfig `json:"fallbacks"`
}

// PreVerifyConfig는 Verifier LLM 호출 전 로컬 사전 검증 게이트 설정이다(P2-1).
// Enabled=false 기본이라 미설정 시 기존 동작과 같다.
type PreVerifyConfig struct {
	Enabled            bool     `json:"enabled"`
	StopOnFirstFailure bool     `json:"stopOnFirstFailure"`
	TimeoutSeconds     int      `json:"timeoutSeconds"`
	Commands           []string `json:"commands"`
	MaxFeedbackBytes   int      `json:"maxFeedbackBytes"`
}

// PartialPreVerifyConfig는 필드 단위 병합용 포인터 버전이다(Commands는 슬라이스
// 전체 교체 — 존재 여부 구분을 위해 포인터).
type PartialPreVerifyConfig struct {
	Enabled            *bool    `json:"enabled"`
	StopOnFirstFailure *bool    `json:"stopOnFirstFailure"`
	TimeoutSeconds     *int     `json:"timeoutSeconds"`
	Commands           []string `json:"commands"`
	MaxFeedbackBytes   *int     `json:"maxFeedbackBytes"`
}

// CheckpointConfig는 작업 체크포인트·롤백 설정이다(P1-2).
type CheckpointConfig struct {
	Enabled bool `json:"enabled"`
}

// PartialCheckpointConfig는 필드 단위 병합용 포인터 버전이다.
type PartialCheckpointConfig struct {
	Enabled *bool `json:"enabled"`
}

// TimeoutsConfig는 무응답(Stall) 감지와 단계별 실행 제한시간이다(P2-2).
// 0이면 해당 항목이 꺼진 것이다(기존 동작과 동일).
type TimeoutsConfig struct {
	StallSeconds int            `json:"stallSeconds"`
	Stages       map[string]int `json:"stages"`
}

// PartialTimeoutsConfig는 필드 단위 병합용 포인터 버전이다.
type PartialTimeoutsConfig struct {
	StallSeconds *int           `json:"stallSeconds"`
	Stages       map[string]int `json:"stages"`
}

// EmbeddingConfig는 선택적 임베딩 서버(OpenAI 호환) 설정이다.
type EmbeddingConfig struct {
	Enabled   bool   `json:"enabled"`
	BaseURL   string `json:"baseURL"`
	Model     string `json:"model"`
	APIKeyEnv string `json:"apiKeyEnv"`
	TimeoutMs int    `json:"timeoutMs"`
}

// 업데이트 채널 값(T5~T7). commit=소스 저장소 origin/{branch} 기준(기본),
// release=GitHub Release 에셋 기준(향후).
const (
	UpdateChannelCommit  = "commit"
	UpdateChannelRelease = "release"
)

// UpdateConfig는 GitHub 원격과 비교한 최신 버전 확인·자체 업데이트 설정이다.
// 기본 채널은 commit이다 — 비공개 저장소에서도 사용자 git 자격 증명만으로
// 동작하는 git ls-remote 방식이라 토큰 설정이 필요 없다.
type UpdateConfig struct {
	Enabled            bool   `json:"enabled"`
	CheckOnStartup     bool   `json:"checkOnStartup"`
	CheckIntervalHours int    `json:"checkIntervalHours"`
	Repo               string `json:"repo"`
	Branch             string `json:"branch"`
	Channel            string `json:"channel"`
	SourceDir          string `json:"sourceDir"`
	TimeoutMs          int    `json:"timeoutMs"`
}

// PartialUpdateConfig는 필드 단위 병합용 포인터 버전이다.
type PartialUpdateConfig struct {
	Enabled            *bool   `json:"enabled"`
	CheckOnStartup     *bool   `json:"checkOnStartup"`
	CheckIntervalHours *int    `json:"checkIntervalHours"`
	Repo               *string `json:"repo"`
	Branch             *string `json:"branch"`
	Channel            *string `json:"channel"`
	SourceDir          *string `json:"sourceDir"`
	TimeoutMs          *int    `json:"timeoutMs"`
}

// ExecutionsRetentionConfig는 logs/executions 런타임 로그의 보존 정책이다.
// 각 수치 기준은 독립이며 0은 '그 기준 끔'을 뜻한다(전부 끄면 실행 로그를
// 자동 정리하지 않는다). KeepRecent는 항상 보존할 최근 실행 수로 0 이하는
// 정규화로 최소 1이 된다(직전 실행 로그 보호).
type ExecutionsRetentionConfig struct {
	MaxAgeDays int `json:"maxAgeDays"` // 기간(일) 초과분 삭제
	MaxCount   int `json:"maxCount"`   // 최대 실행 수 초과분 삭제
	MaxTotalMB int `json:"maxTotalMB"` // 총용량(MB) 상한 — 초과 시 오래된 것부터 삭제
	KeepRecent int `json:"keepRecent"` // 항상 보존할 최근 실행 수
}

// TempPlansRetentionConfig는 고아 TEMP 기획서·raw.txt 덤프의 보존 정책이다.
type TempPlansRetentionConfig struct {
	MaxAgeDays int `json:"maxAgeDays"` // 기간(일) 초과분 삭제, 0=자동 정리 안 함
}

// RetentionConfig는 .dev-flow 런타임 산출물 정리 정책이다.
// 커밋 대상(완료 기획서·_RESULT.json)과 knowledge.db·config.json·mode·
// state.json·sessions/는 어떤 설정에서도 자동 정리 대상이 아니다.
// Enabled=false면 정리 기능 전체(시작 시 자동·문서화된 기본값)가 꺼진다.
type RetentionConfig struct {
	Enabled    bool                      `json:"enabled"`   // 정리 기능 전체 (기본 true)
	OnStartup  bool                      `json:"onStartup"` // 시작 시 백그라운드 자동 정리 (기본 true)
	Executions ExecutionsRetentionConfig `json:"executions"`
	TempPlans  TempPlansRetentionConfig  `json:"tempPlans"`
	// ErrorLogMaxMB는 logs/dev-flow-error.log의 회전 상한(MB)이다.
	// 초과 시 .1로 회전한다(events.jsonl과 같은 백업 1개 방식). 0=회전 안 함.
	ErrorLogMaxMB int `json:"errorLogMaxMB"`
}

// PartialExecutionsRetentionConfig는 필드 단위 병합용 포인터 버전이다.
type PartialExecutionsRetentionConfig struct {
	MaxAgeDays *int `json:"maxAgeDays"`
	MaxCount   *int `json:"maxCount"`
	MaxTotalMB *int `json:"maxTotalMB"`
	KeepRecent *int `json:"keepRecent"`
}

// PartialTempPlansRetentionConfig는 필드 단위 병합용 포인터 버전이다.
type PartialTempPlansRetentionConfig struct {
	MaxAgeDays *int `json:"maxAgeDays"`
}

// PartialRetentionConfig는 필드 단위 병합용 포인터 버전이다.
type PartialRetentionConfig struct {
	Enabled       *bool                             `json:"enabled"`
	OnStartup     *bool                             `json:"onStartup"`
	Executions    *PartialExecutionsRetentionConfig `json:"executions"`
	TempPlans     *PartialTempPlansRetentionConfig  `json:"tempPlans"`
	ErrorLogMaxMB *int                              `json:"errorLogMaxMB"`
}

// RAGConfig는 과거 지식 저장소·검색 설정이다.
type RAGConfig struct {
	Enabled   bool            `json:"enabled"`
	MinScore  float64         `json:"minScore"`
	MaxChars  int             `json:"maxChars"`
	Embedding EmbeddingConfig `json:"embedding"`
}

// PartialEmbeddingConfig는 필드 단위 병합용 포인터 버전이다.
type PartialEmbeddingConfig struct {
	Enabled   *bool   `json:"enabled"`
	BaseURL   *string `json:"baseURL"`
	Model     *string `json:"model"`
	APIKeyEnv *string `json:"apiKeyEnv"`
	TimeoutMs *int    `json:"timeoutMs"`
}

// PartialRAGConfig는 필드 단위 병합용 포인터 버전이다.
type PartialRAGConfig struct {
	Enabled   *bool                   `json:"enabled"`
	MinScore  *float64                `json:"minScore"`
	MaxChars  *int                    `json:"maxChars"`
	Embedding *PartialEmbeddingConfig `json:"embedding"`
}

type Config struct {
	MaxRetries        int  `json:"maxRetries"`
	GitAutoCommit     bool `json:"gitAutoCommit"`
	GitAutoPush       bool `json:"gitAutoPush"`
	IncludeGitContext bool `json:"includeGitContext"`
	// MaxFeedbackBytes는 재시도 피드백 본문의 바이트 상한이다(27번 설계 A2).
	// 0 = 무제한, 음수는 로드 시 기본값(8000) 보정+경고. preVerify의 동명 키와 무관(별개 상한).
	MaxFeedbackBytes int `json:"maxFeedbackBytes"`
	// Language는 UI 언어다("auto"|"ko"|"en", 기본 "auto"). "auto"는
	// DEV_FLOW_LANG·로케일 환경변수를 따른다(i18n.Resolve).
	Language string `json:"language,omitempty"`
	// PromptLanguage는 에이전트 프롬프트 언어다("ko"|"en", 기본 "ko").
	// UI language와 독립적이다 — 명시적으로 "en"을 골라야만 영문 프롬프트를 쓴다.
	PromptLanguage string `json:"promptLanguage,omitempty"`
	// AgentLocale은 자식 프로세스(에이전트 실행) 로케일 정책이다
	// ("force"|"inherit", 기본 "force"). inherit은 사용자의 원래 로케일이
	// UTF-8일 때만 원래 값을 물려준다(agent.ChildLocaleEnv).
	AgentLocale string                 `json:"agentLocale,omitempty"`
	Agents      map[string]AgentConfig `json:"agents"`
	RAG         RAGConfig              `json:"rag"`
	Checkpoint  CheckpointConfig       `json:"checkpoint"`
	Timeouts    TimeoutsConfig         `json:"timeouts"`
	PreVerify   PreVerifyConfig        `json:"preVerify"`
	Update      UpdateConfig           `json:"update"`
	Retention   RetentionConfig        `json:"retention"`
	// Warnings는 로드 중 정규화 경고다(저장 안 함). internal/logger가 config를
	// import하므로 여기서 직접 기록하지 않고 main.go가 기록한다.
	Warnings []string `json:"-"`
}

// PartialConfig represents config with pointer fields for merge detection
// nil values indicate "not set" - allowing lower layers to be preserved
type PartialConfig struct {
	MaxRetries        *int                           `json:"maxRetries"`
	GitAutoCommit     *bool                          `json:"gitAutoCommit"`
	GitAutoPush       *bool                          `json:"gitAutoPush"`
	IncludeGitContext *bool                          `json:"includeGitContext"`
	MaxFeedbackBytes  *int                           `json:"maxFeedbackBytes"`
	Language          *string                        `json:"language"`
	PromptLanguage    *string                        `json:"promptLanguage"`
	AgentLocale       *string                        `json:"agentLocale"`
	Agents            *map[string]PartialAgentConfig `json:"agents"`
	RAG               *PartialRAGConfig              `json:"rag"`
	Checkpoint        *PartialCheckpointConfig       `json:"checkpoint"`
	Timeouts          *PartialTimeoutsConfig         `json:"timeouts"`
	PreVerify         *PartialPreVerifyConfig        `json:"preVerify"`
	Update            *PartialUpdateConfig           `json:"update"`
	Retention         *PartialRetentionConfig        `json:"retention"`
}

func DefaultConfig() Config {
	// 네 역할 기본값은 프리셋 표의 단일 출처를 쓴다(설계 21 — presets.go).
	// AgentPreset이 Args 복사본을 돌려 callers 간 슬라이스 공유가 없다.
	architect, _ := AgentPreset("architect", "claude")
	planner, _ := AgentPreset("planner", "claude")
	builder, _ := AgentPreset("builder", "opencode")
	verifier, _ := AgentPreset("verifier", "claude")
	return Config{
		MaxRetries:        3,
		GitAutoCommit:     true,
		GitAutoPush:       false,
		IncludeGitContext: false,
		MaxFeedbackBytes:  defaultMaxFeedbackBytes,
		Language:          LanguageAuto,
		PromptLanguage:    PromptLanguageKo,
		AgentLocale:       AgentLocaleForce,
		Checkpoint:        CheckpointConfig{Enabled: true}, // P1-2 기본 켜짐(Git 저장소가 아니면 main이 끈다)
		Timeouts:          TimeoutsConfig{},                // P2-2 기본 끔(기존 동작)
		PreVerify: PreVerifyConfig{ // P2-1 기본 끔(기존 동작)
			Enabled:            false,
			StopOnFirstFailure: true,
			TimeoutSeconds:     60,
			MaxFeedbackBytes:   8000,
		},
		RAG: RAGConfig{
			Enabled:  true,
			MinScore: 0.3,
			MaxChars: 4000,
			Embedding: EmbeddingConfig{
				Enabled:   false,
				BaseURL:   "http://localhost:11434/v1",
				Model:     "bge-m3",
				TimeoutMs: 3000,
			},
		},
		Update: UpdateConfig{
			Enabled:            true,
			CheckOnStartup:     true,
			CheckIntervalHours: 24,
			Repo:               version.Repo,
			Branch:             "main",
			Channel:            UpdateChannelCommit,
			TimeoutMs:          5000,
		},
		// 런타임 산출물 보존 정책(기본 켜짐 — 오래된 실행 로그·고아 TEMP만
		// 정리하고 커밋 대상·세션 참조 파일은 보호한다).
		Retention: RetentionConfig{
			Enabled:       true,
			OnStartup:     true,
			Executions:    ExecutionsRetentionConfig{MaxAgeDays: 30, MaxCount: 200, MaxTotalMB: 200, KeepRecent: 20},
			TempPlans:     TempPlansRetentionConfig{MaxAgeDays: 14},
			ErrorLogMaxMB: 5,
		},
		Agents: map[string]AgentConfig{
			// claude 계열은 promptInput=stdin이 기본이다(P0-2): '| tee'는 어댑터가
			// OutputFile으로 변환하므로 stdin과 함께 쓸 수 있고, 대용량 프롬프트도
			// 인자/환경변수 크기 한계(MAX_ARG_STRLEN)에 걸리지 않는다.
			"architect": architect,
			"builder":   builder,
			"verifier":  verifier,
			"planner":   planner,
			"curator": {
				Name: "Claude Code",
				Cmd:  "claude",
				// Curator 는 텍스트만 읽고 JSON 을 출력한다 — 도구 권한이 필요 없다.
				Args:        []string{"--print", "{prompt}"},
				PromptInput: PromptInputStdin,
			},
		},
	}
}

// 정규화 기본값(§7.2·§10).
const (
	defaultRAGMaxChars        = 4000
	defaultEmbeddingTimeoutMs = 3000
)

// NormalizeRAG는 병합이 끝난 RAG 설정의 무효 수치를 안전한 값으로 바꾼다.
// 0/음수 maxChars·timeoutMs 는 "상한 없음/즉시 타임아웃"이 되어 버리므로 기본값으로,
// 음수 minScore 는 0 으로 올린다. 임베딩이 켜졌는데 baseURL·model 이 비면 임베딩만 끈다
// (키워드 검색은 그대로 동작).
func NormalizeRAG(r RAGConfig) RAGConfig {
	if r.MaxChars <= 0 {
		r.MaxChars = defaultRAGMaxChars
	}
	if r.MinScore < 0 {
		r.MinScore = 0
	}
	if r.Embedding.TimeoutMs <= 0 {
		r.Embedding.TimeoutMs = defaultEmbeddingTimeoutMs
	}
	if r.Embedding.Enabled && (strings.TrimSpace(r.Embedding.BaseURL) == "" || strings.TrimSpace(r.Embedding.Model) == "") {
		r.Embedding.Enabled = false
	}
	return r
}

func applyPartialRAG(base RAGConfig, p PartialRAGConfig) RAGConfig {
	r := base
	if p.Enabled != nil {
		r.Enabled = *p.Enabled
	}
	if p.MinScore != nil {
		r.MinScore = *p.MinScore
	}
	if p.MaxChars != nil {
		r.MaxChars = *p.MaxChars
	}
	if e := p.Embedding; e != nil {
		if e.Enabled != nil {
			r.Embedding.Enabled = *e.Enabled
		}
		if e.BaseURL != nil {
			r.Embedding.BaseURL = *e.BaseURL
		}
		if e.Model != nil {
			r.Embedding.Model = *e.Model
		}
		if e.APIKeyEnv != nil {
			r.Embedding.APIKeyEnv = *e.APIKeyEnv
		}
		if e.TimeoutMs != nil {
			r.Embedding.TimeoutMs = *e.TimeoutMs
		}
	}
	return r
}

// applyPartialRetention은 retention 섹션을 필드 단위로 병합한다
// (timeouts·update와 같은 방식).
func applyPartialRetention(base RetentionConfig, p PartialRetentionConfig) RetentionConfig {
	r := base
	if p.Enabled != nil {
		r.Enabled = *p.Enabled
	}
	if p.OnStartup != nil {
		r.OnStartup = *p.OnStartup
	}
	if p.ErrorLogMaxMB != nil {
		r.ErrorLogMaxMB = *p.ErrorLogMaxMB
	}
	if e := p.Executions; e != nil {
		if e.MaxAgeDays != nil {
			r.Executions.MaxAgeDays = *e.MaxAgeDays
		}
		if e.MaxCount != nil {
			r.Executions.MaxCount = *e.MaxCount
		}
		if e.MaxTotalMB != nil {
			r.Executions.MaxTotalMB = *e.MaxTotalMB
		}
		if e.KeepRecent != nil {
			r.Executions.KeepRecent = *e.KeepRecent
		}
	}
	if tp := p.TempPlans; tp != nil {
		if tp.MaxAgeDays != nil {
			r.TempPlans.MaxAgeDays = *tp.MaxAgeDays
		}
	}
	return r
}

// applyPartialUpdate는 update 섹션을 필드 단위로 병합한다.
func applyPartialUpdate(base UpdateConfig, p PartialUpdateConfig) UpdateConfig {
	u := base
	if p.Enabled != nil {
		u.Enabled = *p.Enabled
	}
	if p.CheckOnStartup != nil {
		u.CheckOnStartup = *p.CheckOnStartup
	}
	if p.CheckIntervalHours != nil {
		u.CheckIntervalHours = *p.CheckIntervalHours
	}
	if p.Repo != nil {
		u.Repo = *p.Repo
	}
	if p.Branch != nil {
		u.Branch = *p.Branch
	}
	if p.Channel != nil {
		u.Channel = *p.Channel
	}
	if p.SourceDir != nil {
		u.SourceDir = *p.SourceDir
	}
	if p.TimeoutMs != nil {
		u.TimeoutMs = *p.TimeoutMs
	}
	return u
}

func mergePartialAgentConfig(base AgentConfig, partial PartialAgentConfig) AgentConfig {
	result := base

	if partial.Name != nil {
		result.Name = *partial.Name
	}
	if partial.Cmd != nil {
		result.Cmd = *partial.Cmd
	}
	if partial.Args != nil {
		result.Args = *partial.Args
	}
	if partial.UsePty != nil {
		result.UsePty = *partial.UsePty
	}
	if partial.PromptInput != nil {
		result.PromptInput = *partial.PromptInput
	}
	if partial.Fallbacks != nil {
		result.Fallbacks = append([]AgentConfig{}, (*partial.Fallbacks)...)
	}

	return result
}

func applyPartial(base Config, partial PartialConfig, promptInputUserSet map[string]bool) Config {
	result := base

	if partial.MaxRetries != nil {
		result.MaxRetries = *partial.MaxRetries
	}
	if partial.GitAutoCommit != nil {
		result.GitAutoCommit = *partial.GitAutoCommit
	}
	if partial.GitAutoPush != nil {
		result.GitAutoPush = *partial.GitAutoPush
	}
	if partial.IncludeGitContext != nil {
		result.IncludeGitContext = *partial.IncludeGitContext
	}
	if partial.MaxFeedbackBytes != nil {
		result.MaxFeedbackBytes = *partial.MaxFeedbackBytes
	}
	if partial.Language != nil {
		result.Language = *partial.Language
	}
	if partial.PromptLanguage != nil {
		result.PromptLanguage = *partial.PromptLanguage
	}
	if partial.AgentLocale != nil {
		result.AgentLocale = *partial.AgentLocale
	}

	if partial.RAG != nil {
		result.RAG = applyPartialRAG(result.RAG, *partial.RAG)
	}

	if partial.Checkpoint != nil && partial.Checkpoint.Enabled != nil {
		result.Checkpoint.Enabled = *partial.Checkpoint.Enabled
	}

	if partial.Timeouts != nil {
		if partial.Timeouts.StallSeconds != nil {
			result.Timeouts.StallSeconds = *partial.Timeouts.StallSeconds
		}
		if partial.Timeouts.Stages != nil {
			// 맵은 병합이 아닌 계층 교체다(키별 해석이 모호하지 않게).
			result.Timeouts.Stages = partial.Timeouts.Stages
		}
	}

	if p := partial.PreVerify; p != nil {
		if p.Enabled != nil {
			result.PreVerify.Enabled = *p.Enabled
		}
		if p.StopOnFirstFailure != nil {
			result.PreVerify.StopOnFirstFailure = *p.StopOnFirstFailure
		}
		if p.TimeoutSeconds != nil {
			result.PreVerify.TimeoutSeconds = *p.TimeoutSeconds
		}
		if p.Commands != nil {
			result.PreVerify.Commands = p.Commands
		}
		if p.MaxFeedbackBytes != nil {
			result.PreVerify.MaxFeedbackBytes = *p.MaxFeedbackBytes
		}
	}

	if partial.Update != nil {
		result.Update = applyPartialUpdate(result.Update, *partial.Update)
	}

	if partial.Retention != nil {
		result.Retention = applyPartialRetention(result.Retention, *partial.Retention)
	}

	if partial.Agents != nil {
		if result.Agents == nil {
			result.Agents = make(map[string]AgentConfig)
		}
		for key, partialAgent := range *partial.Agents {
			if baseAgent, exists := result.Agents[key]; exists {
				merged := mergePartialAgentConfig(baseAgent, partialAgent)
				// P0-2 호환 규칙: 사용자 계층(글로벌/로컬)이 이 에이전트를
				// 정의하면서 promptInput을 한 번도 명시하지 않았으면 기본값
				// (claude 계열 stdin)을 상속하지 않는다 — 기존 로컬 설정(예:
				// agy verifier)이 arg 동작을 유지하도록 한다. 글로벌이 명시한
				// 값은 이후 로컬 계층에서 지워지지 않는다.
				if partialAgent.PromptInput != nil {
					promptInputUserSet[key] = true
				} else if !promptInputUserSet[key] {
					merged.PromptInput = ""
				}
				result.Agents[key] = merged
			} else {
				if partialAgent.PromptInput != nil {
					promptInputUserSet[key] = true
				}
				result.Agents[key] = mergePartialAgentConfig(AgentConfig{}, partialAgent)
			}
		}
	}

	return result
}

func GlobalConfigDir() string {
	if xdgHome := os.Getenv("XDG_CONFIG_HOME"); xdgHome != "" {
		return filepath.Join(xdgHome, "dev-flow")
	}

	if customHome := os.Getenv("DEV_FLOW_CONFIG_HOME"); customHome != "" {
		return customHome
	}

	var homeDir string
	if runtime.GOOS == "windows" {
		homeDir = os.Getenv("USERPROFILE")
	} else {
		homeDir = os.Getenv("HOME")
	}

	return filepath.Join(homeDir, ".config", "dev-flow")
}

func GlobalConfigPath() string {
	return filepath.Join(GlobalConfigDir(), "config.json")
}

func LoadConfig() (Config, error) {
	cfg := DefaultConfig()
	// promptInputUserSet: 사용자 계층(글로벌/로컬)이 해당 에이전트 키에
	// promptInput을 명시한 적 있는지 추적한다(P0-2 호환 규칙, applyPartial 참조).
	promptInputUserSet := map[string]bool{}

	globalPath := GlobalConfigPath()
	// 파일 없음만 정상으로 본다 — 권한 오류 등을 무시하면 사용자 설정이
	// 조용히 기본값(gitAutoCommit: true 등)으로 바뀐다.
	if data, readErr := os.ReadFile(globalPath); readErr == nil {
		var partial PartialConfig
		if jsonErr := json.Unmarshal(data, &partial); jsonErr != nil {
			return Config{}, fmt.Errorf("failed to parse global config at %s: %w", globalPath, jsonErr)
		}
		cfg = applyPartial(cfg, partial, promptInputUserSet)
	} else if !errors.Is(readErr, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("failed to read global config at %s: %w", globalPath, readErr)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return Config{}, fmt.Errorf("failed to get working directory: %w", err)
	}

	localPath := filepath.Join(cwd, LocalConfigFile)
	// 파일 없음만 정상으로 본다 — 권한 오류 등을 무시하면 사용자 설정이
	// 조용히 기본값(gitAutoCommit: true 등)으로 바뀐다.
	if data, readErr := os.ReadFile(localPath); readErr == nil {
		var partial PartialConfig
		if jsonErr := json.Unmarshal(data, &partial); jsonErr != nil {
			return Config{}, fmt.Errorf("failed to parse local config at %s: %w", localPath, jsonErr)
		}
		cfg = applyPartial(cfg, partial, promptInputUserSet)
	} else if !errors.Is(readErr, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("failed to read local config at %s: %w", localPath, readErr)
	}

	cfg.RAG = NormalizeRAG(cfg.RAG)
	cfg.PreVerify = NormalizePreVerify(cfg.PreVerify)
	// A2: 최상위 피드백 상한은 0=무제한을 보존하고 음수만 기본값으로 보정한다.
	if cfg.MaxFeedbackBytes < 0 {
		cfg.Warnings = append(cfg.Warnings, "maxFeedbackBytes가 음수여서 기본값(8000)으로 보정")
		cfg.MaxFeedbackBytes = defaultMaxFeedbackBytes
	}
	cfg.Timeouts = NormalizeTimeouts(cfg.Timeouts)
	cfg.Update = NormalizeUpdate(cfg.Update)
	var langWarns []string
	cfg.Language, langWarns = NormalizeLanguage(cfg.Language)
	cfg.Warnings = append(cfg.Warnings, langWarns...)
	var promptLangWarns []string
	cfg.PromptLanguage, promptLangWarns = NormalizePromptLanguage(cfg.PromptLanguage)
	cfg.Warnings = append(cfg.Warnings, promptLangWarns...)
	var agentLocaleWarns []string
	cfg.AgentLocale, agentLocaleWarns = NormalizeAgentLocale(cfg.AgentLocale)
	cfg.Warnings = append(cfg.Warnings, agentLocaleWarns...)
	r, retentionWarns := NormalizeRetention(cfg.Retention)
	cfg.Retention = r
	cfg.Warnings = append(cfg.Warnings, retentionWarns...)
	for role, ac := range cfg.Agents {
		normalized, warns := NormalizeAgentFallbacks(role, ac)
		cfg.Agents[role] = normalized
		cfg.Warnings = append(cfg.Warnings, warns...)
	}
	sort.Strings(cfg.Warnings)
	return cfg, nil
}

// preVerify 기본값 상수(§ P2-1).
const (
	defaultPreVerifyTimeoutSeconds = 60
	defaultPreVerifyMaxFeedback    = 8000
	// defaultMaxFeedbackBytes는 최상위 재시도 피드백 상한 기본값이다(A2).
	// preVerify.MaxFeedbackBytes와 동일 수치지만 별개 설정이다.
	defaultMaxFeedbackBytes = 8000
)

// NormalizePreVerify는 병합이 끝난 preVerify 설정의 무효 수치를 기본값으로
// 정규화한다(<=0 초과). Enabled=false면 그대로 둔다(실행되지 않으므로).
func NormalizePreVerify(p PreVerifyConfig) PreVerifyConfig {
	if p.TimeoutSeconds <= 0 {
		p.TimeoutSeconds = defaultPreVerifyTimeoutSeconds
	}
	if p.MaxFeedbackBytes <= 0 {
		p.MaxFeedbackBytes = defaultPreVerifyMaxFeedback
	}
	return p
}

// NormalizeTimeouts는 음수 설정을 '꺼짐'(0)으로 정규화한다(P2-2).
// 0은 기본값 그대로 — Stall 감지와 단계 제한시간이 모두 비활성이다.
func NormalizeTimeouts(t TimeoutsConfig) TimeoutsConfig {
	if t.StallSeconds < 0 {
		t.StallSeconds = 0
	}
	if len(t.Stages) == 0 {
		return t
	}
	norm := make(map[string]int, len(t.Stages))
	for stage, seconds := range t.Stages {
		if seconds < 0 {
			seconds = 0
		}
		norm[stage] = seconds
	}
	t.Stages = norm
	return t
}

// update 기본값 상수(T2).
const (
	defaultUpdateIntervalHours = 24
	defaultUpdateTimeoutMs     = 5000
	defaultUpdateBranch        = "main"
)

// NormalizeUpdate는 병합이 끝난 update 설정의 무효값을 안전한 기본값으로
// 바꾼다. 0 이하의 interval/timeout은 기본값으로, 알 수 없는 channel은
// commit으로, 빈 repo/branch도 기본값으로 정규화한다.
func NormalizeUpdate(u UpdateConfig) UpdateConfig {
	if u.CheckIntervalHours <= 0 {
		u.CheckIntervalHours = defaultUpdateIntervalHours
	}
	if u.TimeoutMs <= 0 {
		u.TimeoutMs = defaultUpdateTimeoutMs
	}
	if u.Channel != UpdateChannelRelease {
		u.Channel = UpdateChannelCommit
	}
	if strings.TrimSpace(u.Repo) == "" {
		u.Repo = version.Repo
	}
	if strings.TrimSpace(u.Branch) == "" {
		u.Branch = defaultUpdateBranch
	}
	return u
}

// noCleanupEnv는 시작 시 자동 정리를 끄는 환경변수다(CI·스크립트·디버깅용).
const noCleanupEnv = "DEV_FLOW_NO_CLEANUP"

// NormalizeLanguage는 language 설정을 검증한다. ""·"auto"·"ko"·"en"은
// 대소문자·공백을 정리해 그대로 두고, 알 수 없는 값은 "auto"로 바꾸며 경고를
// 돌려준다.
func NormalizeLanguage(lang string) (string, []string) {
	norm := strings.ToLower(strings.TrimSpace(lang))
	switch norm {
	case "", LanguageAuto, LanguageKo, LanguageEn:
		return norm, nil
	default:
		return LanguageAuto, []string{fmt.Sprintf("language: 알 수 없는 값 %q을(를) %q(으)로 정규화했습니다", lang, LanguageAuto)}
	}
}

// NormalizePromptLanguage는 promptLanguage 설정을 검증한다. ""·"ko"는 "ko",
// "en"은 "en"이고, 알 수 없는 값은 기본값 "ko"로 바꾸며 경고를 돌려준다.
// UI language의 auto 해석과는 연동하지 않는다 — 빈 값은 자동 판정이 아니라 ko다.
func NormalizePromptLanguage(v string) (string, []string) {
	norm := strings.ToLower(strings.TrimSpace(v))
	switch norm {
	case "", PromptLanguageKo:
		return PromptLanguageKo, nil
	case PromptLanguageEn:
		return PromptLanguageEn, nil
	default:
		return PromptLanguageKo, []string{fmt.Sprintf("promptLanguage: 알 수 없는 값 %q을(를) %q(으)로 정규화했습니다", v, PromptLanguageKo)}
	}
}

// NormalizeAgentLocale는 agentLocale 설정을 검증한다. ""·"force"는 "force",
// "inherit"은 "inherit"이고, 알 수 없는 값은 기본값 "force"로 바꾸며 경고를
// 돌려준다.
func NormalizeAgentLocale(v string) (string, []string) {
	norm := strings.ToLower(strings.TrimSpace(v))
	switch norm {
	case "", AgentLocaleForce:
		return AgentLocaleForce, nil
	case AgentLocaleInherit:
		return AgentLocaleInherit, nil
	default:
		return AgentLocaleForce, []string{fmt.Sprintf("agentLocale: 알 수 없는 값 %q을(를) %q(으)로 정규화했습니다", v, AgentLocaleForce)}
	}
}

// NormalizeRetention은 병합이 끝난 retention 설정의 무효 수치를 정규화한다.
// 규칙: 음수는 0으로 바꾼다(0은 '그 기준 끔' — 기존 동작 유지). KeepRecent는
// 직전 실행 로그 보호를 위해 0 이하는 최소 1로 올린다. DEV_FLOW_NO_CLEANUP=1
// 환경이면 OnStartup만 false로 둔다(수동 `dev-flow clean`은 그대로 허용).
// 무효값을 바꿀 때마다 경고 문구를 돌려준다(main이 Warnings에 합친다).
func NormalizeRetention(r RetentionConfig) (RetentionConfig, []string) {
	var warns []string
	norm := func(field string, v int) int {
		if v < 0 {
			warns = append(warns, fmt.Sprintf("retention.%s: 음수 값 %d을(를) 0(기준 끔)으로 정규화했습니다", field, v))
			return 0
		}
		return v
	}
	r.Executions.MaxAgeDays = norm("executions.maxAgeDays", r.Executions.MaxAgeDays)
	r.Executions.MaxCount = norm("executions.maxCount", r.Executions.MaxCount)
	r.Executions.MaxTotalMB = norm("executions.maxTotalMB", r.Executions.MaxTotalMB)
	r.TempPlans.MaxAgeDays = norm("tempPlans.maxAgeDays", r.TempPlans.MaxAgeDays)
	r.ErrorLogMaxMB = norm("errorLogMaxMB", r.ErrorLogMaxMB)
	if r.Executions.KeepRecent <= 0 {
		warns = append(warns, "retention.executions.keepRecent: 0 이하는 직전 실행 로그를 잃을 수 있어 최소 1로 정규화했습니다")
		r.Executions.KeepRecent = 1
	}
	if os.Getenv(noCleanupEnv) == "1" {
		r.OnStartup = false
	}
	return r, warns
}

func InitGlobalConfig() error {
	globalDir := GlobalConfigDir()
	configPath := GlobalConfigPath()
	if _, err := os.Stat(configPath); err == nil {
		return fmt.Errorf("global config already exists at %s", configPath)
	}

	if err := os.MkdirAll(globalDir, 0755); err != nil {
		return fmt.Errorf("failed to create global config directory: %w", err)
	}

	cfg := DefaultConfig()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal default config: %w", err)
	}

	if err := os.WriteFile(configPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write global config: %w", err)
	}

	return nil
}

func InitLocalConfig() error {
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}

	localPath := filepath.Join(cwd, LocalConfigFile)
	if _, err := os.Stat(localPath); err == nil {
		return fmt.Errorf("local config already exists at %s", localPath)
	}

	template := `{
  "maxRetries": 3,
  "gitAutoCommit": true,
  "gitAutoPush": false,
  "includeGitContext": true
}`

	if err := os.MkdirAll(filepath.Dir(localPath), 0755); err != nil {
		return fmt.Errorf("failed to create local config directory: %w", err)
	}
	if err := os.WriteFile(localPath, []byte(template), 0644); err != nil {
		return fmt.Errorf("failed to write local config template: %w", err)
	}

	return nil
}

func EnsureGlobalDirs() error {
	globalDir := GlobalConfigDir()
	if err := os.MkdirAll(globalDir, 0755); err != nil {
		return fmt.Errorf("failed to create global config directory: %w", err)
	}
	return nil
}

func EnsureDirectories() error {
	dirs := []string{PlansDir, LogsDir, SessionsDir}

	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	return nil
}

// MigrateLegacyFiles는 이전 버전이 프로젝트 루트에 만든 .dev-flow-state.json,
// .dev-flow-rag.json, dev-flow.config.json을 DataDir 아래 새 경로로 옮긴다.
// LoadConfig보다 먼저 호출해야 기존 프로젝트 설정이 적용된다. 반환하는 notices는
// 이동했거나(무엇이 어디로) 새 경로가 이미 있어 무시된 레거시 파일 안내로,
// 호출자가 사용자에게 보여 준다(조용한 이동·무시 방지). 새 경로에 이미 파일이
// 있으면 덮어쓰지 않고 레거시 파일을 그대로 둔다. 이전 logs/, plans/ 디렉터리는
// 사용자 프로젝트 소유일 수 있으므로 건드리지 않는다.
func MigrateLegacyFiles() (notices []string, err error) {
	pairs := [][2]string{
		{legacyStateFile, StateFile},
		{legacyRAGFile, RAGFile},
		{legacyLocalConfigFile, LocalConfigFile},
	}
	for _, p := range pairs {
		src, dst := p[0], p[1]
		if _, err := os.Stat(src); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return notices, fmt.Errorf("failed to inspect legacy file %s: %w", src, err)
		}
		if _, err := os.Stat(dst); err == nil {
			notices = append(notices, fmt.Sprintf("%s 는 무시됩니다 — %s 가 이미 있습니다. 확인 후 레거시 파일을 삭제하세요.", src, dst))
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return notices, fmt.Errorf("failed to inspect %s: %w", dst, err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return notices, fmt.Errorf("failed to create directory for %s: %w", dst, err)
		}
		if err := os.Rename(src, dst); err != nil {
			return notices, fmt.Errorf("failed to migrate %s to %s: %w", src, dst, err)
		}
		notices = append(notices, fmt.Sprintf("%s → %s 로 이동했습니다.", src, dst))
	}
	return notices, nil
}

func CheckGitRepo() bool {
	_, err := os.Stat(".git")
	return err == nil
}

func LocalConfigExists() bool {
	cwd, err := os.Getwd()
	if err != nil {
		return false
	}
	localPath := filepath.Join(cwd, LocalConfigFile)
	_, err = os.Stat(localPath)
	return err == nil
}

func WriteLocalConfig(cfg Config) error {
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}

	localPath := filepath.Join(cwd, LocalConfigFile)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(localPath), 0755); err != nil {
		return fmt.Errorf("failed to create local config directory: %w", err)
	}
	if err := os.WriteFile(localPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write local config: %w", err)
	}

	return nil
}

// LoadMode는 저장된 실행 모드를 읽는다. 파일이 없거나 읽기·파싱에 실패하면 ModeBuild다.
func LoadMode() workflow.Mode {
	data, err := os.ReadFile(ModeFile)
	if err != nil {
		return workflow.ModeBuild
	}
	return workflow.ParseMode(strings.TrimSpace(string(data)))
}

// SaveMode는 실행 모드를 ModeFile에 원자적으로 쓴다(tmp → rename).
func SaveMode(m workflow.Mode) error {
	if err := os.MkdirAll(DataDir, 0o755); err != nil {
		return fmt.Errorf("모드 디렉터리 생성 실패: %w", err)
	}
	tmp := ModeFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(string(m)), 0o644); err != nil {
		return fmt.Errorf("모드 파일 쓰기 실패: %w", err)
	}
	if err := os.Rename(tmp, ModeFile); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("모드 파일 교체 실패: %w", err)
	}
	return nil
}
