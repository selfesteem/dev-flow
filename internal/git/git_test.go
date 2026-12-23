package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// initRepo는 테스트용 임시 Git 저장소를 만들고 프로세스 CWD를 그곳으로 옮긴다.
// 외부 네트워크/원격 저장소 없이 로컬 bare 저장소만 사용한다.
func initRepo(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)

	runGit(t, "init", "-b", "main")
}

// runGit는 테스트 저장소 식별 정보를 주입해 git 하위 명령을 실행한다.
func runGit(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v 실패: %v\n%s", args, err, out)
	}
	return string(out)
}

// commitAll은 현재 모든 변경을 커밋해 baseline을 만든다.
func commitAll(t *testing.T, msg string) {
	t.Helper()
	runGit(t, "add", "-A")
	runGit(t, "commit", "-m", msg)
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatalf("파일 쓰기 실패 %s: %v", name, err)
	}
}

func statusMap(changes []FileChange) map[string]string {
	m := make(map[string]string, len(changes))
	for _, c := range changes {
		m[c.Path] = c.Status
	}
	return m
}

func TestStatusShortParsesUntrackedModifiedStaged(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	writeFile(t, "tracked.txt", "original\n")
	commitAll(t, "initial")

	writeFile(t, "tracked.txt", "changed\n") // 수정(unstaged)
	writeFile(t, "staged.txt", "staged\n")   // 신규
	runGit(t, "add", "staged.txt")           // staged
	writeFile(t, "untracked.txt", "new\n")   // 미추적

	changes, err := StatusShort()
	if err != nil {
		t.Fatalf("StatusShort 실패: %v", err)
	}

	m := statusMap(changes)
	if m["tracked.txt"] != " M" {
		t.Errorf("tracked.txt 상태 = %q, 기대 \" M\"", m["tracked.txt"])
	}
	if m["staged.txt"] != "A " {
		t.Errorf("staged.txt 상태 = %q, 기대 \"A \"", m["staged.txt"])
	}
	if m["untracked.txt"] != "??" {
		t.Errorf("untracked.txt 상태 = %q, 기대 \"??\"", m["untracked.txt"])
	}
}

func TestDetectSensitive(t *testing.T) {
	changes := []FileChange{
		{Status: "??", Path: ".env"},
		{Status: "??", Path: "key.pem"},
		{Status: "??", Path: "service-account-prod.json"},
		{Status: " M", Path: "main.go"},
		{Status: "??", Path: "README.md"},
	}

	detected := DetectSensitive(changes, DefaultSensitivePatterns())

	paths := make(map[string]bool, len(detected))
	for _, c := range detected {
		paths[c.Path] = true
	}
	if !paths[".env"] || !paths["key.pem"] || !paths["service-account-prod.json"] {
		t.Errorf("민감 파일 미감지: 감지 목록 = %v", detected)
	}
	if paths["main.go"] || paths["README.md"] {
		t.Errorf("일반 파일을 민감 파일로 오판: %v", detected)
	}
}

func TestStageFilesStagesOnlySpecifiedAndPreservesUserStaged(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	writeFile(t, "user.txt", "user staged this\n")
	runGit(t, "add", "user.txt") // 사용자가 미리 stage해둔 변경 — 보존 대상
	writeFile(t, "ours.txt", "pipeline change\n")

	if err := StageFiles([]string{"ours.txt"}); err != nil {
		t.Fatalf("StageFiles 실패: %v", err)
	}

	out := runGit(t, "diff", "--cached", "--name-only")
	for _, want := range []string{"user.txt", "ours.txt"} {
		if !strings.Contains(out, want) {
			t.Errorf("스테이징 목록에 %s 없음:\n%s", want, out)
		}
	}
	if strings.Contains(out, "base.txt") {
		t.Errorf("이미 커밋된 파일이 스테이징됨:\n%s", out)
	}
}

func TestCommitReturnsHashAndClearsStatus(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	writeFile(t, "feature.txt", "feature\n")
	if err := StageFiles([]string{"feature.txt"}); err != nil {
		t.Fatalf("StageFiles 실패: %v", err)
	}

	hash, err := Commit("feat: AI_PLAN_TEST_stage2")
	if err != nil {
		t.Fatalf("Commit 실패: %v", err)
	}
	if len(hash) < 7 {
		t.Errorf("커밋 해시가 너무 짧음: %q", hash)
	}

	if out, err := StatusShort(); err != nil {
		t.Fatalf("StatusShort 실패: %v", err)
	} else if len(out) != 0 {
		t.Errorf("커밋 후 status가 비어있지 않음: %v", out)
	}
}

func TestValidatePushReadinessNoRemote(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	err := ValidatePushReadiness()
	if err == nil {
		t.Fatal("remote가 없는데 에러가 nil")
	}
	if !strings.Contains(err.Error(), "origin") {
		t.Errorf("에러 메시지에 원인(origin) 미포함: %v", err)
	}
}

func TestValidatePushReadinessNoUpstream(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	bare := t.TempDir()
	runGit(t, "init", "--bare", bare)
	runGit(t, "remote", "add", "origin", bare)

	if err := ValidatePushReadiness(); err == nil {
		t.Fatal("upstream이 없는데 에러가 nil")
	} else if !strings.Contains(err.Error(), "upstream") {
		t.Errorf("에러 메시지에 원인(upstream) 미포함: %v", err)
	}

	// upstream 설정 후에는 검증 통과
	runGit(t, "push", "-u", "origin", "main")
	if err := ValidatePushReadiness(); err != nil {
		t.Errorf("upstream 설정 후에도 실패: %v", err)
	}
}

// 신규 디렉터리는 파일 단위로 확장되어야 한다 — 디렉터리 축약("?? config/")는
// git add config/가 내부 .env까지 스테이징하는 민감 파일 우회 경로가 된다(C1).
func TestStatusShortUntrackedDirExpandsToFiles(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	if err := os.MkdirAll("config", 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, "config/.env", "SECRET=1\n")
	writeFile(t, "config/app.go", "package config\n")

	changes, err := StatusShort()
	if err != nil {
		t.Fatalf("StatusShort 실패: %v", err)
	}

	m := statusMap(changes)
	if _, ok := m["config/.env"]; !ok {
		t.Errorf("config/.env가 파일 단위로 나열되지 않음: %v", changes)
	}
	if _, ok := m["config/app.go"]; !ok {
		t.Errorf("config/app.go가 파일 단위로 나열되지 않음: %v", changes)
	}
	if _, ok := m["config/"]; ok {
		t.Errorf("디렉터리 엔트리 축약은 민감 파일 탐지를 우회한다: %v", changes)
	}
}

// 공백/비ASCII 파일명은 Git이 인용·이스케이프하지만 파서는 원래 경로를 반환해야 한다(I2).
func TestStatusShortHandlesSpacesAndUnicodePaths(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	writeFile(t, "a b.txt", "x\n")
	writeFile(t, "한글파일.txt", "x\n")

	changes, err := StatusShort()
	if err != nil {
		t.Fatalf("StatusShort 실패: %v", err)
	}

	m := statusMap(changes)
	if _, ok := m["a b.txt"]; !ok {
		t.Errorf("공백 파일명이 파싱되지 않음: %v", changes)
	}
	if _, ok := m["한글파일.txt"]; !ok {
		t.Errorf("비ASCII 파일명이 파싱되지 않음: %v", changes)
	}
}

// rename 엔트리(R/C)는 대상 경로를 반환해야 한다 — 파서가 "old -> new"를
// 단일 경로로 취급하면 탐지·스테이징이 모두 깨진다(I2).
func TestStatusShortRenameReportsDestinationPath(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	writeFile(t, "old.txt", "content\n")
	commitAll(t, "initial")

	runGit(t, "mv", "old.txt", "renamed file.txt")

	changes, err := StatusShort()
	if err != nil {
		t.Fatalf("StatusShort 실패: %v", err)
	}

	found := false
	for _, c := range changes {
		if c.Path == "old -> renamed file.txt" {
			t.Errorf("rename이 단일 경로로 결합됨: %v", changes)
		}
		if c.Path == "renamed file.txt" && (c.Status[0] == 'R' || c.Status[0] == 'A') {
			found = true
		}
	}
	if !found {
		t.Errorf("rename 대상 경로가 누락됨: %v", changes)
	}
}

// 저장소 하위 디렉터리에서 실행해도 git status --porcelain=v1은 루트 기준 경로를
// 돌려준다. StatusShort가 이를 그대로 넘기는 한 CollectReview·IsRuntimeArtifact는
// 루트 기준 경로로만 판정하므로 하위 디렉터리 실행으로 오판하지 않는다(과제1 ②).
func TestStatusShortRootRelativeFromSubdir(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")
	if err := os.MkdirAll(".dev-flow/plans/20261211_abcdef0_TEMP", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".dev-flow/plans/20261211_abcdef0_TEMP/stage1_TEMP.json", "{}\n")
	writeFile(t, "feature.go", "package main\n")
	if err := os.MkdirAll("sub", 0o755); err != nil {
		t.Fatal(err)
	}

	t.Chdir("sub") // 저장소 하위 디렉터리에서 실행

	changes, err := StatusShort()
	if err != nil {
		t.Fatalf("StatusShort 실패: %v", err)
	}
	paths := make(map[string]bool, len(changes))
	for _, c := range changes {
		paths[c.Path] = true
		if c.Path == "sub" || strings.HasPrefix(c.Path, "sub/") || strings.HasPrefix(c.Path, "../") {
			t.Errorf("하위 디렉터리 기준 경로가 섞임: %q", c.Path)
		}
	}
	if !paths[".dev-flow/plans/20261211_abcdef0_TEMP/stage1_TEMP.json"] {
		t.Errorf("루트 기준 TEMP 기획서 경로가 없음: %v", paths)
	}
	if !paths["feature.go"] {
		t.Errorf("루트 기준 feature.go가 없음: %v", paths)
	}

	// CollectReview도 같은 경로 기준으로 런타임 판정을 한다.
	review, err := CollectReview()
	if err != nil {
		t.Fatalf("CollectReview 실패: %v", err)
	}
	if len(review.Runtime) != 1 || review.Runtime[0] != ".dev-flow/plans/20261211_abcdef0_TEMP/stage1_TEMP.json" {
		t.Errorf("subdir 실행 시 Runtime = %v, want TEMP 기획서 1개", review.Runtime)
	}
}

// C1 종단 보장: 신규 디렉터리 내부의 민감 파일이 커밋에 포함되지 않아야 한다.
func TestCommitExcludesSensitiveInsideUntrackedDir(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	if err := os.MkdirAll("config", 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, "config/.env", "SECRET=1\n")
	writeFile(t, "config/app.go", "package config\n")

	changes, err := StatusShort()
	if err != nil {
		t.Fatalf("StatusShort 실패: %v", err)
	}

	sensitive := DetectSensitive(changes, DefaultSensitivePatterns())
	sensitiveSet := make(map[string]bool, len(sensitive))
	for _, s := range sensitive {
		sensitiveSet[s.Path] = true
	}
	if !sensitiveSet["config/.env"] {
		t.Fatalf("config/.env가 민감 파일로 감지되지 않음: %v", sensitive)
	}

	var paths []string
	for _, c := range changes {
		if !sensitiveSet[c.Path] {
			paths = append(paths, c.Path)
		}
	}
	if err := StageFiles(paths); err != nil {
		t.Fatalf("StageFiles 실패: %v", err)
	}
	if _, err := Commit("feat: dir exclusion test"); err != nil {
		t.Fatalf("Commit 실패: %v", err)
	}

	out := runGit(t, "show", "--name-only", "--format=", "HEAD")
	if strings.Contains(out, ".env") {
		t.Errorf("민감 파일이 커밋에 포함됨:\n%s", out)
	}
	if !strings.Contains(out, "app.go") {
		t.Errorf("정상 파일이 커밋에 누락됨:\n%s", out)
	}
}

// StagedFiles는 인덱스에 이미 올라간 파일 목록을 반환한다(커밋 전 민감 재검사용).
func TestStagedFilesReturnsIndexContents(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	writeFile(t, "user.txt", "user staged\n")
	runGit(t, "add", "user.txt")

	staged, err := StagedFiles()
	if err != nil {
		t.Fatalf("StagedFiles 실패: %v", err)
	}
	if len(staged) != 1 || staged[0] != "user.txt" {
		t.Errorf("staged = %v, want [user.txt]", staged)
	}

	runGit(t, "reset")

	staged, err = StagedFiles()
	if err != nil {
		t.Fatalf("StagedFiles 실패: %v", err)
	}
	if len(staged) != 0 {
		t.Errorf("unstaged 후 staged = %v, want 비움", staged)
	}
}

// I6 회귀: .env 변형(.env.local, .env.production)은 가장 흔한 비밀 파일이다.
func TestDetectSensitiveCoversEnvVariants(t *testing.T) {
	changes := []FileChange{
		{Status: "??", Path: ".env.local"},
		{Status: "??", Path: ".env.production"},
		{Status: "??", Path: "prod.env"},
		{Status: "??", Path: "tls.key"},
		// 오탐 방지: 일반 파일은 감지하면 안 된다
		{Status: " M", Path: "environment.go"},
		{Status: " M", Path: "config.yaml"},
	}

	detected := DetectSensitive(changes, DefaultSensitivePatterns())
	paths := make(map[string]bool, len(detected))
	for _, c := range detected {
		paths[c.Path] = true
	}
	for _, secret := range []string{".env.local", ".env.production", "prod.env", "tls.key"} {
		if !paths[secret] {
			t.Errorf("민감 파일 미감지: %s (감지 목록 %v)", secret, detected)
		}
	}
	for _, normal := range []string{"environment.go", "config.yaml"} {
		if paths[normal] {
			t.Errorf("일반 파일 오탐: %s", normal)
		}
	}
}

// CollectReview: 검토 데이터 수집(StatusShort + 민감 감지) — mainmodel에서 이동.
func TestCollectReview(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	if err := os.MkdirAll("config", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "config/.env", "SECRET=1\n")
	writeFile(t, "config/app.go", "package config\n")

	review, err := CollectReview()
	if err != nil {
		t.Fatalf("CollectReview 실패: %v", err)
	}
	m := statusMap(review.Changes)
	if _, ok := m["config/app.go"]; !ok {
		t.Errorf("변경 목록에 app.go 없음: %v", review.Changes)
	}
	foundSensitive := false
	for _, s := range review.Sensitive {
		if s == "config/.env" {
			foundSensitive = true
		}
	}
	if !foundSensitive {
		t.Errorf("민감 목록에 config/.env 없음: %v", review.Sensitive)
	}
}

// ExecuteCommit: 민감 제외 스테이징 + 커밋의 결과 유형(정상/무변경/staged 민감/실패).
func TestExecuteCommitOutcomes(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	if err := os.MkdirAll("config", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "config/.env", "SECRET=1\n")
	writeFile(t, "config/app.go", "package config\n")

	hash, outcome, detail := ExecuteCommit("feat: t1")
	if outcome != CommitOK {
		t.Fatalf("outcome = %v detail=%q, want CommitOK", outcome, detail)
	}
	if len(hash) < 7 {
		t.Errorf("hash = %q", hash)
	}
	out := runGit(t, "show", "--name-only", "--format=", "HEAD")
	if strings.Contains(out, ".env") || !strings.Contains(out, "app.go") {
		t.Errorf("커밋 내용 불일치:\n%s", out)
	}

	// 무변경
	_, outcome, _ = ExecuteCommit("feat: t2")
	if outcome != CommitNothing {
		t.Errorf("outcome = %v, want CommitNothing", outcome)
	}

	// 이미 stage된 민감 파일 → 중단
	writeFile(t, "key.pem", "KEY\n")
	runGit(t, "add", "key.pem")
	_, outcome, detail = ExecuteCommit("feat: t3")
	if outcome != CommitStagedSensitive {
		t.Errorf("outcome = %v, want CommitStagedSensitive", outcome)
	}
	if !strings.Contains(detail, "key.pem") {
		t.Errorf("detail에 파일명 없음: %q", detail)
	}
	// 커밋이 추가로 생성되지 않았는지 확인
	count := strings.TrimSpace(runGit(t, "rev-list", "--count", "HEAD"))
	if count != "2" {
		t.Errorf("커밋 수 = %s, want 2 (초기+첫 커밋)", count)
	}
}

// Stage5 리뷰 I2 — 원문 보존 덤프(.dev-flow/plans/*.raw.txt)는 자동 커밋에서 제외된다.
// 과거 빌드가 이미 추적한 상황(gitignore 우회)도 스테이징 필터로 막는다.
func TestExecuteCommitExcludesRawPreservationFiles(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	if err := os.MkdirAll(".dev-flow/plans", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".dev-flow/plans/AI_PLAN_TEST.json.raw.txt", "깨진 원문 덤프\n")
	runGit(t, "add", "-f", ".dev-flow/plans/AI_PLAN_TEST.json.raw.txt")
	commitAll(t, "accidentally tracked raw dump")

	writeFile(t, "feature.txt", "feature\n")                                   // 파이프라인 변경
	writeFile(t, ".dev-flow/plans/AI_PLAN_TEST.json.raw.txt", "다시 깨진 원문 덤프\n") // 수정 발생

	_, outcome, _ := ExecuteCommit("feat: pipeline change")
	if outcome != CommitOK {
		t.Fatalf("ExecuteCommit 결과 = %v, want CommitOK", outcome)
	}

	names := runGit(t, "show", "--name-only", "--pretty=format:", "HEAD")
	if !strings.Contains(names, "feature.txt") {
		t.Errorf("일반 변경이 커밋에서 누락됨:\n%s", names)
	}
	if strings.Contains(names, "raw.txt") {
		t.Errorf("원문 보존 파일이 커밋에 포함됨:\n%s", names)
	}
}

// dev-flow 런타임 산출물 판정 — dev-flow가 쓰는 경로만 대상이고
// 사용자 프로젝트의 동명 디렉터리 내 일반 파일은 제외하지 않는다.
func TestIsRuntimeArtifact(t *testing.T) {
	cases := map[string]bool{
		".dev-flow/state.json":                        true,
		".dev-flow/state.json.tmp":                    true,
		".dev-flow/rag.json":                          true,
		".dev-flow/knowledge.db":                      true,
		".dev-flow/knowledge.db-wal":                  true,
		".dev-flow/knowledge.db-shm":                  true,
		".dev-flow/knowledge.db-journal":              true,
		".dev-flow/logs/dev-flow-error.log":           true,
		".dev-flow/logs/events.jsonl":                 true,
		".dev-flow/logs/events.jsonl.1":               true,
		".dev-flow/logs/executions/abc123.log":        true,
		".dev-flow/sessions/x.json":                   true,
		".dev-flow/models/all-MiniLM-L6-v2.onnx":      true,
		".dev-flow/plans/AI_PLAN_X_TEMP.json.raw.txt": true,
		".dev-flow/plans/AI_PLAN_X.json":              false, // 기획서는 커밋 대상
		".dev-flow/plans/AI_PLAN_X_RESULT.json":       false, // 검증 결과도 커밋 대상
		".dev-flow-state.json":                        true,  // 레거시 경로
		".dev-flow-rag.json":                          true,  // 레거시 경로
		".dev-flow/config.json":                       false, // 프로젝트 설정은 커밋 대상
		".dev-flow/plans/sub/x.json":                  false,
		// TEMP 기획서·TEMP 업무 폴더는 확정 전 산출물이라 BUILD 커밋에서 자동 제외한다.
		".dev-flow/plans/20261211_abcdef0_TEMP/work.json":        true,
		".dev-flow/plans/20261211_abcdef0_TEMP/PLAN.md":          true,
		".dev-flow/plans/20261211_abcdef0_TEMP/stage1_TEMP.json": true,
		".dev-flow/plans/20261211_t_slug/stage2_TEMP.json":       true,
		".dev-flow/plans/20261211_t_slug/PLAN_TEMP.md":           true,
		".dev-flow/plans/AI_PLAN_20261211_abcdef0_TEMP.json":     true,
		".dev-flow/plans/PLAN_20261211_abcdef0_TEMP.md":          true,
		".dev-flow/plans/20261211_t_slug/stage2.json":            false, // 확정 단계
		".dev-flow/plans/20261211_t_slug/work.json":              false,
		".dev-flow/plans/20261211_t_slug/PLAN.md":                false,
		"docs/stage1_TEMP.json":                                  false, // 사용자 파일
		"PLAN_TEMP.md":                                           false,
		// 확정 폴더의 _RESULT.json은 커밋 대상이고, raw 덤프는 진단물이라 제외된다.
		".dev-flow/plans/20261211_t_slug/stage1_RESULT.json":       false,
		".dev-flow/plans/20261211_t_slug/stage1_TEMP.json.raw.txt": true,
		".dev-flow/plans/20261211_t_slug/stage2.json.raw.txt":      true,
		".dev-flow/plans/20261211_abcdef0_TEMP/stage1.json":        true, // 폴더 룰이 우선
		".dev-flow/plans/20261211_abcdef0_TEMP/stage1_RESULT.json": true,
		".dev-flow/plans/20261211_my_work/work.json":               false, // _TEMP가 아닌 일반 폴더
		".dev-flow/plans/20261211_my_work/stage1_TEMP.json":        true,  // 이름은 TEMP 기획서
		"docs/notes_TEMP/PLAN.md":                                  false, // plans 밖의 _TEMP 폴더
		"docs/AI_PLAN_20261211_abcdef0_TEMP.json":                  false,
		".dev-flow/plans/AI_PLAN_X_TEMP.json":                      false, // 느슨한 옛 이름(agent 엄격 패턴과 같은 범위)
		".dev-flow/plans/PLAN_ABC_TEMP.md":                         false,
		"logs/dev-flow-error.log":                                  true, // 레거시 dev-flow 산출물
		"logs/events.jsonl":                                        true,
		"logs/executions/e.log":                                    true,
		"logs/app.go":                                              false, // 사용자 logs 패키지
		"plans/AI_PLAN_X.json":                                     false, // 사용자 plans 디렉터리
		"sessions/handler.go":                                      false, // 사용자 sessions 패키지
		"sub/.dev-flow/state.json":                                 false, // 루트 외 경로
		"main.go":                                                  false,
	}
	for path, want := range cases {
		if got := IsRuntimeArtifact(path); got != want {
			t.Errorf("IsRuntimeArtifact(%q) = %v, want %v", path, got, want)
		}
	}
}

// .gitignore가 없는 대상 프로젝트에서도 런타임 산출물이 커밋되지 않는다.
func TestExecuteCommitExcludesRuntimeArtifactsWithoutGitignore(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	for _, d := range []string{".dev-flow/logs/executions", ".dev-flow/plans", "logs"} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, ".dev-flow/state.json", "{}\n")
	writeFile(t, ".dev-flow/rag.json", "{}\n")
	writeFile(t, ".dev-flow/logs/events.jsonl", "{}\n")
	writeFile(t, ".dev-flow/logs/dev-flow-error.log", "err\n")
	writeFile(t, ".dev-flow/logs/executions/e1.log", "raw\n")
	writeFile(t, "logs/app.go", "package logs\n")          // 사용자 파일 — 커밋돼야 함
	writeFile(t, ".dev-flow/plans/AI_PLAN_T.json", "{}\n") // 기획서 — 커밋돼야 함
	writeFile(t, ".dev-flow/config.json", "{}\n")          // 프로젝트 설정 — 커밋돼야 함
	writeFile(t, "feature.go", "package main\n")

	review, err := CollectReview()
	if err != nil {
		t.Fatalf("CollectReview 실패: %v", err)
	}
	if len(review.Runtime) != 5 {
		t.Errorf("Runtime = %v, want 5개", review.Runtime)
	}

	_, outcome, detail := ExecuteCommit("feat: runtime exclusion")
	if outcome != CommitOK {
		t.Fatalf("outcome = %v detail=%q, want CommitOK", outcome, detail)
	}
	names := runGit(t, "show", "--name-only", "--pretty=format:", "HEAD")
	for _, want := range []string{"feature.go", "logs/app.go", ".dev-flow/plans/AI_PLAN_T.json", ".dev-flow/config.json"} {
		if !strings.Contains(names, want) {
			t.Errorf("%s 커밋 누락:\n%s", want, names)
		}
	}
	for _, bad := range []string{".dev-flow/state.json", ".dev-flow/rag.json", ".dev-flow/logs/"} {
		if strings.Contains(names, bad) {
			t.Errorf("런타임 파일 %s 가 커밋됨:\n%s", bad, names)
		}
	}
}

// BUILD 커밋: 확정 업무 폴더(work.json·stage{K}.json·_RESULT.json·PLAN.md)는 커밋되고
// 확정 전 TEMP 업무 폴더와 평면 TEMP 기획서·raw 덤프는 자동 제외된다(과제1 ③).
func TestExecuteCommitKeepsFinalWorkDirExcludesTemp(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	final := ".dev-flow/plans/20261211_t_slug"
	temp := ".dev-flow/plans/20261211_abcdef0_TEMP"
	for _, d := range []string{final, temp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, final+"/work.json", "{}\n")
	writeFile(t, final+"/stage1.json", "{}\n")
	writeFile(t, final+"/stage1_RESULT.json", "{}\n")
	writeFile(t, final+"/PLAN.md", "# p\n")
	writeFile(t, temp+"/work.json", "{}\n")
	writeFile(t, temp+"/stage1_TEMP.json", "{}\n")
	writeFile(t, temp+"/stage1_TEMP.json.raw.txt", "raw\n")
	writeFile(t, ".dev-flow/plans/AI_PLAN_20261211_abcdef0_TEMP.json", "{}\n")
	writeFile(t, "feature.go", "package main\n")

	review, err := CollectReview()
	if err != nil {
		t.Fatalf("CollectReview 실패: %v", err)
	}
	runtimeSet := make(map[string]bool, len(review.Runtime))
	for _, p := range review.Runtime {
		runtimeSet[p] = true
	}
	for _, want := range []string{temp + "/work.json", temp + "/stage1_TEMP.json", temp + "/stage1_TEMP.json.raw.txt", ".dev-flow/plans/AI_PLAN_20261211_abcdef0_TEMP.json"} {
		if !runtimeSet[want] {
			t.Errorf("Runtime에 %s 없음: %v", want, review.Runtime)
		}
	}
	for _, bad := range []string{final + "/work.json", final + "/stage1.json", final + "/stage1_RESULT.json", final + "/PLAN.md", "feature.go"} {
		if runtimeSet[bad] {
			t.Errorf("확정 파일 %s가 런타임으로 오판됨: %v", bad, review.Runtime)
		}
	}

	_, outcome, detail := ExecuteCommit("feat: work dir")
	if outcome != CommitOK {
		t.Fatalf("outcome = %v detail=%q, want CommitOK", outcome, detail)
	}
	names := strings.Fields(runGit(t, "show", "--name-only", "--pretty=format:", "HEAD"))
	committed := make(map[string]bool, len(names))
	for _, n := range names {
		committed[n] = true
	}
	for _, want := range []string{final + "/work.json", final + "/stage1.json", final + "/stage1_RESULT.json", final + "/PLAN.md", "feature.go"} {
		if !committed[want] {
			t.Errorf("확정 업무 파일 %s 커밋 누락", want)
		}
	}
	for _, bad := range []string{temp + "/work.json", temp + "/stage1_TEMP.json", temp + "/stage1_TEMP.json.raw.txt", ".dev-flow/plans/AI_PLAN_20261211_abcdef0_TEMP.json"} {
		if committed[bad] {
			t.Errorf("확정 전 산출물 %s가 커밋됨", bad)
		}
	}
}

// 런타임 파일만 변경된 경우 커밋하지 않는다.
func TestExecuteCommitNothingWhenOnlyRuntimeArtifacts(t *testing.T) {
	initRepo(t)

	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")
	if err := os.MkdirAll(".dev-flow", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".dev-flow/state.json", "{}\n")

	if _, outcome, _ := ExecuteCommit("feat: none"); outcome != CommitNothing {
		t.Errorf("outcome = %v, want CommitNothing", outcome)
	}
}

func TestRuntimeArtifactModeFile(t *testing.T) {
	if !IsRuntimeArtifact(".dev-flow/mode") {
		t.Error(".dev-flow/mode는 런타임 산출물이어야 한다")
	}
}

func TestExecuteCommitPathsOnlyCommitsGivenPath(t *testing.T) {
	initRepo(t)
	writeFile(t, "b.go", "package b\n")
	commitAll(t, "base")
	writeFile(t, "b.go", "package b // changed\n")
	runGit(t, "add", "b.go")
	writeFile(t, "a.md", "# plan\n")

	hash, outcome, detail := ExecuteCommitPaths("docs: x", []string{"a.md"})
	if outcome != CommitOK || hash == "" {
		t.Fatalf("outcome=%v hash=%q detail=%q", outcome, hash, detail)
	}
	files := strings.Fields(runGit(t, "show", "--name-only", "--pretty=format:", "HEAD"))
	if len(files) != 1 || files[0] != "a.md" {
		t.Fatalf("HEAD 커밋 파일 = %v, want [a.md]", files)
	}
	staged, err := StagedFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(staged) != 1 || staged[0] != "b.go" {
		t.Fatalf("staged = %v, want [b.go]", staged)
	}
}

func TestExecuteCommitPathsNothing(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.md", "x\n")
	commitAll(t, "base")
	_, outcome, _ := ExecuteCommitPaths("docs: x", []string{"a.md"})
	if outcome != CommitNothing {
		t.Fatalf("outcome=%v, want CommitNothing", outcome)
	}
}

// PLAN 커밋(ExecuteCommitPaths)은 BUILD 커밋의 런타임 산출물 제외(IsRuntimeArtifact)
// 영향을 받지 않는다(과제1 ④) — 지정 경로만 커밋하고 민감 패턴만 걸러낸다.
// 호출부는 확정 업무 폴더의 PLAN.md·work.json만 넘기므로 TEMP 제외 규칙과 만나지 않는다.
func TestExecuteCommitPathsIgnoresRuntimeArtifactFilter(t *testing.T) {
	initRepo(t)
	writeFile(t, "base.txt", "base\n")
	commitAll(t, "base")
	if err := os.MkdirAll(".dev-flow/plans/20261211_t_slug", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".dev-flow/plans/20261211_t_slug/PLAN.md", "# p\n")
	writeFile(t, ".dev-flow/plans/20261211_t_slug/work.json", "{}\n")
	writeFile(t, ".dev-flow/plans/AI_PLAN_20261211_abcdef0_TEMP.json", "{}\n") // BUILD 커밋에선 자동 제외

	// PLAN 모드의 실제 대상(확정 폴더 PLAN.md·work.json)은 그대로 커밋된다.
	_, outcome, detail := ExecuteCommitPaths("docs: work", []string{
		".dev-flow/plans/20261211_t_slug/PLAN.md",
		".dev-flow/plans/20261211_t_slug/work.json",
	})
	if outcome != CommitOK {
		t.Fatalf("outcome=%v detail=%q, want CommitOK", outcome, detail)
	}
	files := strings.Fields(runGit(t, "show", "--name-only", "--pretty=format:", "HEAD"))
	if len(files) != 2 {
		t.Fatalf("HEAD 커밋 파일 = %v, want PLAN.md·work.json 2개", files)
	}

	// 지정 경로에는 런타임 제외가 적용되지 않는다 — IsRuntimeArtifact가 true여도
	// 민감 패턴만 걸러질 뿐 커밋된다("지정 경로만 커밋" 규칙 고정).
	if !IsRuntimeArtifact(".dev-flow/plans/AI_PLAN_20261211_abcdef0_TEMP.json") {
		t.Fatal("대조용 경로가 런타임 산출물이 아님(테스트 전제 깨짐)")
	}
	_, outcome, detail = ExecuteCommitPaths("docs: temp", []string{".dev-flow/plans/AI_PLAN_20261211_abcdef0_TEMP.json"})
	if outcome != CommitOK {
		t.Fatalf("TEMP 경로 outcome=%v detail=%q, want CommitOK(지정 경로는 런타임 필터 대상 아님)", outcome, detail)
	}
}

func TestExecuteCommitPathsSensitive(t *testing.T) {
	initRepo(t)
	writeFile(t, ".env", "SECRET=1\n")
	_, outcome, _ := ExecuteCommitPaths("docs: x", []string{".env"})
	if outcome != CommitStagedSensitive {
		t.Fatalf("outcome=%v, want CommitStagedSensitive", outcome)
	}
}

func TestOtherChangesExcludesTargetAndRuntime(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.md", "x\n")
	writeFile(t, "b.go", "package b\n")
	if err := os.MkdirAll(".dev-flow", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".dev-flow/mode", "plan\n")

	got, err := OtherChanges([]string{"a.md"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "b.go" {
		t.Fatalf("OtherChanges = %v, want [b.go]", got)
	}
}

// 저장소 하위 디렉터리에서 실행해도 cwd 기준 경로를 루트 기준으로 바꿔 커밋·비교한다.
func TestExecuteCommitPathsFromSubdirectory(t *testing.T) {
	initRepo(t)
	writeFile(t, "b.go", "package b\n")
	commitAll(t, "base")
	if err := os.MkdirAll("sub/.dev-flow/plans", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "sub/.dev-flow/plans/PLAN_x.md", "# plan\n")
	writeFile(t, "sub/.dev-flow/mode", "plan\n")
	writeFile(t, "b.go", "package b // changed\n")
	t.Chdir("sub")

	others, err := OtherChanges([]string{".dev-flow/plans/PLAN_x.md"})
	if err != nil {
		t.Fatal(err)
	}
	if len(others) != 1 || others[0] != "b.go" {
		t.Fatalf("OtherChanges = %v, want [b.go]", others)
	}
	hash, outcome, detail := ExecuteCommitPaths("docs: x", []string{".dev-flow/plans/PLAN_x.md"})
	if outcome != CommitOK || hash == "" {
		t.Fatalf("outcome=%v hash=%q detail=%q", outcome, hash, detail)
	}
	files := strings.Fields(runGit(t, "show", "--name-only", "--pretty=format:", "HEAD"))
	if len(files) != 1 || files[0] != "sub/.dev-flow/plans/PLAN_x.md" {
		t.Fatalf("HEAD 커밋 파일 = %v", files)
	}
}

// AheadOfUpstream — upstream(과 origin)이 없으면 오류 없이 0, bare 원격을
// push -u로 붙인 뒤 로컬 커밋을 쌓으면 그 개수를 반환한다.
func TestAheadOfUpstream(t *testing.T) {
	initRepo(t)
	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	// upstream·origin 없음 — "push할 것 없음"은 오류가 아니다.
	ahead, err := AheadOfUpstream()
	if err != nil {
		t.Fatalf("upstream 없음: %v", err)
	}
	if ahead != 0 {
		t.Errorf("upstream 없음 ahead = %d, want 0", ahead)
	}

	// bare 원격을 만들고 push -u로 upstream을 붙인다.
	remote := filepath.Join(t.TempDir(), "remote.git")
	runGit(t, "init", "--bare", remote)
	runGit(t, "remote", "add", "origin", remote)
	runGit(t, "push", "-u", "origin", "main")

	ahead, err = AheadOfUpstream()
	if err != nil {
		t.Fatalf("upstream 설정 직후: %v", err)
	}
	if ahead != 0 {
		t.Errorf("동기화 직후 ahead = %d, want 0", ahead)
	}

	writeFile(t, "a.txt", "a\n")
	commitAll(t, "second")
	writeFile(t, "b.txt", "b\n")
	commitAll(t, "third")

	ahead, err = AheadOfUpstream()
	if err != nil {
		t.Fatalf("AheadOfUpstream 실패: %v", err)
	}
	if ahead != 2 {
		t.Errorf("ahead = %d, want 2", ahead)
	}
}
