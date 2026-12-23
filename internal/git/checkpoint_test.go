package git

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// P1-2 체크포인트·롤백 — 임시 Git 저장소 시나리오 테스트.

// statusPorcelain은 현재 'git status --porcelain' 원문을 반환한다(비교용).
func statusPorcelain(t *testing.T) string {
	t.Helper()
	out, err := runGitOutput("status", "--porcelain")
	if err != nil {
		t.Fatalf("git status 실패: %v", err)
	}
	return out
}

// headSha는 현재 HEAD sha를 반환한다.
func headSha(t *testing.T) string {
	t.Helper()
	out, err := runGitOutput("rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("git rev-parse HEAD 실패: %v", err)
	}
	return strings.TrimSpace(out)
}

// 사용자의 기존 수정(worktree)·staged 변경이 있던 상태로 체크포인트를 만들고,
// Builder 흉내(추가 수정·신규 파일·staging) 후 롤백하면 시작 시점으로 돌아온다.
func TestCheckpointRollbackRestoresUserChanges(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.txt", "v1")
	commitAll(t, "baseline")

	// 사용자 작업 전 상태: a.txt 수정(워킹트리) + b.txt 신규(staged).
	writeFile(t, "a.txt", "v2")
	writeFile(t, "b.txt", "b1")
	runGit(t, "add", "b.txt")

	before := statusPorcelain(t)

	cp, err := CreateCheckpoint("task_1_abc")
	if err != nil {
		t.Fatalf("CreateCheckpoint 실패: %v", err)
	}

	// 체크포인트 생성은 워킹 트리를 바꾸지 않는다.
	if after := statusPorcelain(t); after != before {
		t.Errorf("체크포인트 생성 전후 status 불일치:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	// Builder 흉내: a.txt 추가 수정 + c.txt/d.txt 신규 생성 후 스테이징.
	writeFile(t, "a.txt", "v3-builder")
	writeFile(t, "c.txt", "c")
	writeFile(t, "d.txt", "d")
	runGit(t, "add", "c.txt", "d.txt")

	deleted, err := RollbackCheckpoint(cp)
	if err != nil {
		t.Fatalf("RollbackCheckpoint 실패: %v", err)
	}

	// a.txt는 사용자 수정(v2)으로, b.txt는 staged 상태로 복원된다.
	if got, _ := os.ReadFile("a.txt"); string(got) != "v2" {
		t.Errorf("a.txt = %q, want %q (사용자 수정 복원)", got, "v2")
	}
	if got, _ := os.ReadFile("b.txt"); string(got) != "b1" {
		t.Errorf("b.txt = %q, want %q", got, "b1")
	}
	m := statusMap(mustStatus(t))
	if st, ok := m["b.txt"]; !ok || st != "A " {
		t.Errorf("b.txt status = %q, want \"A \" (staged 유지)", st)
	}
	if _, ok := m["c.txt"]; ok {
		t.Error("c.txt가 인덱스에 남아 있음")
	}
	if _, ok := m["d.txt"]; ok {
		t.Error("d.txt가 인덱스에 남아 있음")
	}

	// Builder가 만든 신규 파일은 삭제되고 삭제 목록에 보고된다.
	for _, f := range []string{"c.txt", "d.txt"} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s가 삭제되지 않음", f)
		}
	}
	deletedSet := map[string]bool{}
	for _, f := range deleted {
		deletedSet[f] = true
	}
	if !deletedSet["c.txt"] || !deletedSet["d.txt"] {
		t.Errorf("삭제 보고 목록에 c.txt/d.txt 누락: %v", deleted)
	}

	// 롤백 후 ref는 정리된다.
	if _, err := runGitOutput("rev-parse", "--verify", cp.Ref); err == nil {
		t.Errorf("체크포인트 ref가 남아 있음: %s", cp.Ref)
	}
}

// Builder가 커밋까지 한 경우 롤백하면 HEAD가 시작 시점으로 돌아온다.
func TestCheckpointRollbackResetsBuilderCommits(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.txt", "v1")
	commitAll(t, "baseline")

	cp, err := CreateCheckpoint("task_2_def")
	if err != nil {
		t.Fatalf("CreateCheckpoint 실패: %v", err)
	}

	writeFile(t, "a.txt", "builder")
	runGit(t, "add", "a.txt")
	runGit(t, "commit", "-m", "builder commit")
	if headSha(t) == cp.Head {
		t.Fatal("테스트 전제 위반: Builder 커밋 후에도 HEAD가 그대로임")
	}

	if _, err := RollbackCheckpoint(cp); err != nil {
		t.Fatalf("RollbackCheckpoint 실패: %v", err)
	}
	if got := headSha(t); got != cp.Head {
		t.Errorf("롤백 후 HEAD = %s, want %s", got, cp.Head)
	}
	if got, _ := os.ReadFile("a.txt"); string(got) != "v1" {
		t.Errorf("a.txt = %q, want %q", got, "v1")
	}
}

// .dev-flow/ 런타임 산출물은 롤백 대상에서 제외된다(보존).
func TestCheckpointRollbackPreservesDevFlowDir(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.txt", "v1")
	commitAll(t, "baseline")

	cp, err := CreateCheckpoint("task_3_ghi")
	if err != nil {
		t.Fatalf("CreateCheckpoint 실패: %v", err)
	}

	// Builder가 .dev-flow 런타임 파일을 만들고 코드도 수정했다.
	writeFile(t, "a.txt", "dirty")
	if err := os.MkdirAll(".dev-flow/logs", 0o755); err != nil {
		t.Fatalf("mkdir 실패: %v", err)
	}
	writeFile(t, ".dev-flow/logs/events.jsonl", "{}")
	writeFile(t, ".dev-flow/state.json", "{}")

	deleted, err := RollbackCheckpoint(cp)
	if err != nil {
		t.Fatalf("RollbackCheckpoint 실패: %v", err)
	}
	for _, f := range deleted {
		if strings.HasPrefix(f, ".dev-flow/") {
			t.Errorf(".dev-flow/ 파일이 삭제 목록에 포함됨: %s", f)
		}
	}
	for _, f := range []string{".dev-flow/state.json", ".dev-flow/logs/events.jsonl"} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s가 보존되지 않음: %v", f, err)
		}
	}
	// 코드 수정은 롤백된다.
	if got, _ := os.ReadFile("a.txt"); string(got) != "v1" {
		t.Errorf("a.txt = %q, want v1", got)
	}
}

// 깨끗한 저장소(stash create 결과 없음)에서도 생성·롤백이 동작한다.
func TestCheckpointCleanRepo(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.txt", "v1")
	commitAll(t, "baseline")

	cp, err := CreateCheckpoint("task_4_jkl")
	if err != nil {
		t.Fatalf("CreateCheckpoint 실패: %v", err)
	}
	if cp.Sha != cp.Head || cp.IndexSha != cp.Head {
		t.Errorf("깨끗한 저장소 체크포인트 = %+v, Sha/IndexSha == Head여야 함", cp)
	}

	writeFile(t, "a.txt", "changed")
	if _, err := RollbackCheckpoint(cp); err != nil {
		t.Fatalf("RollbackCheckpoint 실패: %v", err)
	}
	if got, _ := os.ReadFile("a.txt"); string(got) != "v1" {
		t.Errorf("a.txt = %q, want v1", got)
	}
}

// DropCheckpoint는 ref만 삭제하고 워킹 트리를 건드리지 않는다.
func TestDropCheckpointKeepsWorktree(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.txt", "v1")
	commitAll(t, "baseline")

	cp, err := CreateCheckpoint("task_5_mno")
	if err != nil {
		t.Fatalf("CreateCheckpoint 실패: %v", err)
	}
	writeFile(t, "a.txt", "v2")

	if err := DropCheckpoint(cp); err != nil {
		t.Fatalf("DropCheckpoint 실패: %v", err)
	}
	if got, _ := os.ReadFile("a.txt"); string(got) != "v2" {
		t.Errorf("a.txt = %q, want v2 (워킹 트리 무변경)", got)
	}
	if _, err := runGitOutput("rev-parse", "--verify", cp.Ref); err == nil {
		t.Error("ref가 삭제되지 않음")
	}
}

// Checkpoint는 JSON 직렬화가 가능해야 한다(세션 저장용).
func TestCheckpointJSONRoundTrip(t *testing.T) {
	cp := Checkpoint{
		Ref:       "refs/dev-flow/checkpoints/task_6",
		Sha:       "abc123",
		IndexSha:  "def456",
		Head:      "789abc",
		Untracked: []string{"x.txt", "y.txt"},
	}
	data, err := json.Marshal(cp)
	if err != nil {
		t.Fatalf("marshal 실패: %v", err)
	}
	var back Checkpoint
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal 실패: %v", err)
	}
	if back.Ref != cp.Ref || back.Sha != cp.Sha || back.IndexSha != cp.IndexSha ||
		back.Head != cp.Head || len(back.Untracked) != 2 || back.Untracked[1] != "y.txt" {
		t.Errorf("JSON 왕복 불일치: %+v", back)
	}
}

// DiffStatAgainst는 롤백 제안 화면의 변경 요약을 반환한다.
func TestDiffStatAgainst(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.txt", "v1")
	commitAll(t, "baseline")

	cp, err := CreateCheckpoint("task_7_pqr")
	if err != nil {
		t.Fatalf("CreateCheckpoint 실패: %v", err)
	}
	writeFile(t, "a.txt", "v2")

	stat, err := DiffStatAgainst(cp.Sha)
	if err != nil {
		t.Fatalf("DiffStatAgainst 실패: %v", err)
	}
	if !strings.Contains(stat, "a.txt") {
		t.Errorf("diff --stat 출력에 a.txt 없음: %q", stat)
	}
}

// mustStatus는 StatusShort 래퍼(테스트 편의).
func mustStatus(t *testing.T) []FileChange {
	t.Helper()
	changes, err := StatusShort()
	if err != nil {
		t.Fatalf("StatusShort 실패: %v", err)
	}
	return changes
}
