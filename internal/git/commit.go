package git

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// 커밋 검토·실행 도메인 — Stage3에서 mainmodel.go에서 이동했다.
// UI(msg 구성·로그)는 mainmodel이 담당하고, 판단과 실행은 이 파일이 담당한다.

// Review는 커밋 전 검토 데이터다.
type Review struct {
	Changes   []FileChange
	Sensitive []string // 민감 파일 경로(커밋 제외 대상)
	Runtime   []string // dev-flow 런타임 산출물 경로(커밋 자동 제외 대상)
}

// runtimeArtifactExact는 dev-flow가 프로젝트 루트(CWD)에 만드는 런타임 파일이다.
// 경로는 git status 기준(저장소 루트 상대)이며, dev-flow는 루트에서 실행된다.
// 루트 직하 파일은 .dev-flow/ 이전 버전의 레거시 경로다(마이그레이션 전 잔존 대비).
var runtimeArtifactExact = map[string]bool{
	".dev-flow/state.json":           true, // 세션 상태 (internal/session)
	".dev-flow/state.json.tmp":       true, // 세션 원자적 쓰기 임시 파일
	".dev-flow/rag.json":             true, // 구 RAG 파일(미사용)
	".dev-flow/mode":                 true, // 실행 모드 선택값
	".dev-flow/mode.tmp":             true, // 모드 원자적 쓰기 임시 파일
	".dev-flow/knowledge.db":         true, // 지식 저장소 (rag/)
	".dev-flow/knowledge.db-wal":     true,
	".dev-flow/knowledge.db-shm":     true,
	".dev-flow/knowledge.db-journal": true,
	".dev-flow-state.json":           true, // 레거시 세션 상태
	".dev-flow-state.json.tmp":       true, // 레거시 세션 임시 파일
	".dev-flow-rag.json":             true, // 레거시 RAG 영속화
	// 레거시 logs/ 아래 dev-flow 고유 이름 — logs/는 마이그레이션하지 않으므로
	// 업그레이드 전 산출물이 남아 있을 수 있다(같은 디렉터리의 사용자 파일은 대상 아님).
	"logs/dev-flow-error.log": true,
	"logs/events.jsonl":       true,
	"logs/events.jsonl.1":     true,
	// T4: 시작 시 자동 정리의 마지막 실행 시각(하루 1회 제한용).
	".dev-flow/logs/.last-cleanup":     true,
	".dev-flow/logs/.last-cleanup.tmp": true,
}

// runtimeArtifactPrefixes는 dev-flow 전용 런타임 디렉터리다. 기획서(.dev-flow/plans/)는
// 커밋 대상이므로 포함하지 않는다.
var runtimeArtifactPrefixes = []string{
	".dev-flow/logs/",     // 에러 로그·구조화 이벤트·실행 원문 로그
	".dev-flow/sessions/", // 세션 디렉터리
	".dev-flow/models/",   // 레거시(구 ONNX 임베딩 모델 — 현재 미사용)
	"logs/executions/",    // 레거시 실행 원문 로그
}

// IsRuntimeArtifact는 path가 dev-flow 런타임 산출물인지 판정한다.
// .dev-flow/ 아래에서도 dev-flow가 실제로
// 쓰는 런타임 경로만 대상으로 한다(사용자 파일 오제외 방지). 원문 보존 덤프
// (*.raw.txt, Stage5)도 진단물이므로 포함한다.
func IsRuntimeArtifact(path string) bool {
	if runtimeArtifactExact[path] {
		return true
	}
	for _, p := range runtimeArtifactPrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return strings.HasSuffix(path, ".raw.txt") || isTempPlanArtifact(path)
}

// plansPrefix는 기획서 저장소 경로다(저장소 루트 상대).
const plansPrefix = ".dev-flow/plans/"

// tempPlanNameRe는 확정 전 TEMP 기획서 파일명이다 — AI_PLAN_{날짜8}_{해시7}_TEMP.json,
// PLAN_{날짜8}_{해시7}_TEMP.md, 업무 폴더 안 stage{K}_TEMP.json·PLAN_TEMP.md.
// agent.IsTempPlanFile의 정규식들과 같은 범위다(import 순환 회피용 복제) — 판정 일치는
// internal/agent의 TestIsTempPlanFileMatchesGitRuntimeArtifact 표가 지키므로 한쪽만
// 고치면 테스트가 실패한다. 생산자(agent.go·plandoc.go·workdir.go)는 항상 엄격한
// 형식으로만 쓰므로 느슨한 옛 패턴(AI_PLAN_X_TEMP.json 등)을 제외해도 안전하다.
var tempPlanNameRe = regexp.MustCompile(`^(AI_PLAN_\d{8}_[0-9a-f]{7}_TEMP\.json|PLAN_\d{8}_[0-9a-f]{7}_TEMP\.md|stage\d+_TEMP\.json|PLAN_TEMP\.md)$`)

// isTempPlanArtifact는 path가 .dev-flow/plans/ 아래의 확정 전 산출물인지 판정한다 —
// TEMP 업무 폴더(*_TEMP/) 안의 모든 파일과 TEMP 기획서. 확정 리네임 전 파일이 BUILD 커밋에
// 섞이지 않게 한다(PLAN 커밋은 지정 경로만 커밋하므로 영향 없음).
func isTempPlanArtifact(path string) bool {
	if !strings.HasPrefix(path, plansPrefix) {
		return false
	}
	rest := strings.TrimPrefix(path, plansPrefix)
	if i := strings.Index(rest, "/"); i >= 0 && strings.HasSuffix(rest[:i], "_TEMP") {
		return true
	}
	return tempPlanNameRe.MatchString(filepath.Base(path))
}

// CollectReview는 변경 파일 목록과 민감 파일·런타임 산출물을 수집한다.
func CollectReview() (Review, error) {
	changes, err := StatusShort()
	if err != nil {
		return Review{}, err
	}
	sensitive := DetectSensitive(changes, DefaultSensitivePatterns())
	sensitiveSet := make(map[string]bool, len(sensitive))
	paths := make([]string, 0, len(sensitive))
	for _, s := range sensitive {
		paths = append(paths, s.Path)
		sensitiveSet[s.Path] = true
	}
	var runtime []string
	for _, c := range changes {
		if !sensitiveSet[c.Path] && IsRuntimeArtifact(c.Path) {
			runtime = append(runtime, c.Path)
		}
	}
	return Review{Changes: changes, Sensitive: paths, Runtime: runtime}, nil
}

// CommitOutcome은 ExecuteCommit의 결과 유형이다.
type CommitOutcome int

const (
	CommitOK              CommitOutcome = iota
	CommitNothing                       // 비민감 변경이 없어 커밋하지 않음
	CommitStagedSensitive               // 이미 stage된 민감 파일이 있어 중단
	CommitFailed                        // git 동작 실패
)

// ExecuteCommit은 민감 파일을 제외한 변경만 스테이징하고 커밋한다.
// 사용자가 미리 stage한 파일은 임의 해제하지 않으며, staged 민감 파일이
// 있으면 커밋을 중단한다(Stage2 I1). message는 workflow.CommitMessage로 생성한다.
// 반환값: (커밋 해시, 결과 유형, 상세 사유/파일 목록)
func ExecuteCommit(message string) (string, CommitOutcome, string) {
	changes, err := StatusShort()
	if err != nil {
		return "", CommitFailed, err.Error()
	}
	sensitive := DetectSensitive(changes, DefaultSensitivePatterns())
	sensitiveSet := make(map[string]bool, len(sensitive))
	for _, s := range sensitive {
		sensitiveSet[s.Path] = true
	}

	// 사용자가 미리 stage한 파일을 임의 해제하지 않는 플랜 제약 하에,
	// staged 민감 파일이 있으면 조용히 커밋하는 대신 중단한다.
	staged, err := StagedFiles()
	if err != nil {
		return "", CommitFailed, err.Error()
	}
	var stagedSensitive []string
	for _, p := range staged {
		if sensitiveSet[p] {
			stagedSensitive = append(stagedSensitive, p)
		}
	}
	if len(stagedSensitive) > 0 {
		return "", CommitStagedSensitive, fmt.Sprintf(
			"이미 스테이징된 민감 파일이 있어 커밋을 중단했습니다: %s — 해당 파일을 unstage한 뒤 다시 시도하세요",
			strings.Join(stagedSensitive, ", "))
	}

	// 민감 파일·런타임 산출물(세션·로그·RAG·원문 보존 덤프) 제외 — 대상 프로젝트
	// .gitignore에 의존하지 않는다(Stage5 리뷰 I2 확장). diff·stat(diff.go)와 같은
	// 필터를 commitTargets로 공유한다.
	targets := commitTargets(changes, sensitiveSet)
	paths := make([]string, 0, len(targets))
	for _, c := range targets {
		paths = append(paths, c.Path)
	}
	if len(paths) == 0 {
		return "", CommitNothing, "커밋할 파일이 없습니다 (모든 변경이 민감 파일 제외 대상일 수 있음)"
	}
	if err := StageFiles(paths); err != nil {
		return "", CommitFailed, err.Error()
	}
	hash, err := Commit(message)
	if err != nil {
		return "", CommitFailed, err.Error()
	}
	return hash, CommitOK, ""
}

// repoRelPaths는 현재 디렉터리 기준 경로를 저장소 루트 상대 경로(StatusShort 반환 형식)로
// 바꾸고 그 접두(`git rev-parse --show-prefix`, 루트면 "")를 함께 돌려준다 —
// 저장소 하위 디렉터리에서 실행해도 porcelain 경로와 비교할 수 있게 한다.
func repoRelPaths(paths []string) ([]string, string, error) {
	out, err := runGitOutput("rev-parse", "--show-prefix")
	if err != nil {
		return nil, "", err
	}
	prefix := strings.TrimSpace(out)
	rel := make([]string, 0, len(paths))
	for _, p := range paths {
		rel = append(rel, filepath.ToSlash(filepath.Clean(filepath.Join(prefix, p))))
	}
	return rel, prefix, nil
}

// topPathspecs는 저장소 루트 상대 경로를 현재 디렉터리와 무관한 pathspec(`:(top)`)으로 바꾼다.
func topPathspecs(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, ":(top)"+p)
	}
	return out
}

// ExecuteCommitPaths는 지정한 경로만 커밋한다(PLAN 모드 기획 문서 커밋용).
// paths는 현재 디렉터리 기준 경로이며 저장소 루트 상대 경로로 바꿔 비교한다. 민감 패턴에 걸리는
// 경로가 있으면 CommitStagedSensitive로 중단하고, 지정 경로에 변경이 없으면
// CommitNothing을 반환한다. `git commit -- paths`는 지정 경로만 커밋하므로
// 사용자가 미리 stage한 다른 항목은 index에 그대로 남는다.
func ExecuteCommitPaths(message string, paths []string) (string, CommitOutcome, string) {
	// 지정 경로(현재 디렉터리 기준) 중 실제 변경이 있는 것만 대상으로 한다 —
	// PLAN 커밋 대상 계산과 diff·stat(diff.go)이 같은 규칙을 공유한다.
	targets, err := PathTargets(paths)
	if err != nil {
		return "", CommitFailed, err.Error()
	}
	if len(targets) == 0 {
		return "", CommitNothing, "지정한 경로에 커밋할 변경이 없습니다"
	}
	if sensitive := DetectSensitive(targets, DefaultSensitivePatterns()); len(sensitive) > 0 {
		names := make([]string, 0, len(sensitive))
		for _, s := range sensitive {
			names = append(names, s.Path)
		}
		return "", CommitStagedSensitive, fmt.Sprintf(
			"지정 경로에 민감 파일이 있어 커밋을 중단했습니다: %s", strings.Join(names, ", "))
	}
	targetPaths := make([]string, 0, len(targets))
	for _, c := range targets {
		targetPaths = append(targetPaths, c.Path)
	}
	// 신규(untracked) 파일은 add 후에야 pathspec 커밋에 포함된다.
	specs := topPathspecs(targetPaths)
	if err := StageFiles(specs); err != nil {
		return "", CommitFailed, err.Error()
	}
	args := append([]string{"commit", "-m", message, "--"}, specs...)
	if _, err := runGitOutput(args...); err != nil {
		return "", CommitFailed, err.Error()
	}
	hash, err := runGitOutput("rev-parse", "HEAD")
	if err != nil {
		return "", CommitFailed, err.Error()
	}
	return strings.TrimSpace(hash), CommitOK, ""
}

// OtherChanges는 변경 목록에서 paths와 런타임 산출물을 뺀 경로를 반환한다
// (PLAN 커밋에서 제외된 다른 변경이 있음을 경고하기 위함). paths는 현재 디렉터리 기준이며,
// 런타임 산출물(.dev-flow/…)도 현재 디렉터리 기준으로 판정한다.
func OtherChanges(paths []string) ([]string, error) {
	paths, prefix, err := repoRelPaths(paths)
	if err != nil {
		return nil, err
	}
	changes, err := StatusShort()
	if err != nil {
		return nil, err
	}
	skip := make(map[string]bool, len(paths))
	for _, p := range paths {
		skip[p] = true
	}
	var others []string
	for _, c := range changes {
		if skip[c.Path] || IsRuntimeArtifact(c.Path) ||
			(prefix != "" && strings.HasPrefix(c.Path, prefix) && IsRuntimeArtifact(strings.TrimPrefix(c.Path, prefix))) {
			continue
		}
		others = append(others, c.Path)
	}
	return others, nil
}
