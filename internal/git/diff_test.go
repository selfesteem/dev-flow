package git

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// commitTargets는 민감 파일·런타임 산출물을 제외하고 순서를 유지해야 한다.
func TestCommitTargetsExcludesSensitiveAndRuntime(t *testing.T) {
	got := commitTargets([]FileChange{
		{" M", "main.go"}, {"??", ".env"}, {"??", ".dev-flow/state.json"}, {"??", "new.go"},
	}, map[string]bool{".env": true})
	want := []FileChange{{" M", "main.go"}, {"??", "new.go"}}
	if len(got) != len(want) {
		t.Fatalf("commitTargets = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("commitTargets[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

// tracked 수정 + untracked 신규가 한 목록에서 각각 계산되어야 한다(문서 18 결정 2).
func TestDiffStatTrackedAndUntracked(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.txt", "1\n2\n3\n")
	commitAll(t, "base")
	writeFile(t, "a.txt", "1\nX\n3\n4\n") // +2 −1
	writeFile(t, "b.txt", "b\nb\n")       // 신규 +2 −0

	targets, err := BuildCommitTargets()
	if err != nil {
		t.Fatalf("BuildCommitTargets 실패: %v", err)
	}
	got, err := DiffStat(targets)
	if err != nil {
		t.Fatalf("DiffStat 실패: %v", err)
	}
	want := []StatLine{{"a.txt", 2, 1, false}, {"b.txt", 2, 0, false}}
	if len(got) != len(want) {
		t.Fatalf("DiffStat = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("DiffStat[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

// 공백·비ASCII 파일명, 새 디렉터리 안의 새 파일이 파일 단위로 나와야 한다(리뷰 초점 4).
func TestDiffStatUntrackedNestedAndSpaces(t *testing.T) {
	initRepo(t)
	if err := os.MkdirAll("dir/sub", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "dir/sub/my file.txt", "nested\n")
	writeFile(t, "한글.txt", "한글\n")

	got, err := DiffStat([]FileChange{{"??", "dir/sub/my file.txt"}, {"??", "한글.txt"}})
	if err != nil {
		t.Fatalf("DiffStat 실패: %v", err)
	}
	want := []StatLine{{"dir/sub/my file.txt", 1, 0, false}, {"한글.txt", 1, 0, false}}
	if len(got) != len(want) {
		t.Fatalf("DiffStat = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("DiffStat[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

// 바이너리 새 파일은 내용을 줄 수로 세지 않고 Binary로 표시한다(리뷰 초점 5).
func TestDiffStatBinaryUntracked(t *testing.T) {
	initRepo(t)
	writeFile(t, "img.bin", "a\x00b")

	got, err := DiffStat([]FileChange{{"??", "img.bin"}})
	if err != nil {
		t.Fatalf("DiffStat 실패: %v", err)
	}
	want := []StatLine{{"img.bin", 0, 0, true}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("DiffStat = %v, want %v", got, want)
	}
}

// HEAD가 없는 첫 커밋 저장소에서는 모든 대상을 새 파일로 처리한다(문서 18 결정 2).
func TestDiffStatNoHead(t *testing.T) {
	initRepo(t) // 커밋 없음
	writeFile(t, "a.txt", "1\n2\n")

	got, err := DiffStat([]FileChange{{"??", "a.txt"}})
	if err != nil {
		t.Fatalf("DiffStat 실패: %v", err)
	}
	want := []StatLine{{"a.txt", 2, 0, false}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("DiffStat = %v, want %v", got, want)
	}
}

func TestFormatStat(t *testing.T) {
	got := FormatStat([]StatLine{{"a.go", 3, 1, false}, {"img.png", 0, 0, true}})
	want := []string{"   a.go | +3 −1", "   img.png | Binary", "2 files changed, +3 −1"}
	if len(got) != len(want) {
		t.Fatalf("FormatStat = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("FormatStat[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if FormatStat(nil) != nil {
		t.Errorf("빈 입력 = %v, want nil", FormatStat(nil))
	}
}

// diff는 민감 파일을 건너뛰고 index를 수정하지 않아야 한다(실패 기준).
func TestDiffIncludesUntrackedAndSkipsSensitive(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.txt", "original\n")
	commitAll(t, "base")
	writeFile(t, "a.txt", "changed\n")
	writeFile(t, "new.go", "package new\n")
	writeFile(t, ".env", "SECRET=1\n")

	before := runGit(t, "diff", "--cached", "--name-only")
	targets, err := BuildCommitTargets()
	if err != nil {
		t.Fatalf("BuildCommitTargets 실패: %v", err)
	}
	out, err := Diff(targets, MaxDiffBytes)
	if err != nil {
		t.Fatalf("Diff 실패: %v", err)
	}
	after := runGit(t, "diff", "--cached", "--name-only")
	if before != after {
		t.Errorf("Diff 실행 전후 index가 변경됨:\nbefore=%q\nafter=%q", before, after)
	}
	for _, want := range []string{"a.txt", "new.go", "+package"} {
		if !strings.Contains(out, want) {
			t.Errorf("diff에 %s 없음:\n%s", want, out)
		}
	}
	if strings.Contains(out, ".env") {
		t.Errorf("diff에 민감 파일(.env) 노출:\n%s", out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("diff에 ANSI 이스케이프 포함:\n%s", out)
	}
}

// 예산 초과 시 라인 경계에서 잘라 안내 문구로 마무리한다(문서 18 결정 4).
func TestDiffTruncates(t *testing.T) {
	initRepo(t)
	var content strings.Builder
	for i := 0; i < 1000; i++ {
		content.WriteString("line ")
		content.WriteString(strconv.Itoa(i))
		content.WriteString("\n")
	}
	writeFile(t, "big.txt", content.String())

	out, err := Diff([]FileChange{{"??", "big.txt"}}, 500)
	if err != nil {
		t.Fatalf("Diff 실패: %v", err)
	}
	limit := 500 + len(DiffTruncatedNotice) + 1
	if len(out) > limit {
		t.Errorf("diff 길이 = %d, want ≤ %d", len(out), limit)
	}
	if !strings.HasSuffix(out, DiffTruncatedNotice) {
		t.Errorf("안내 문구로 끝나지 않음: …%q", out[max(0, len(out)-80):])
	}
	if len(out) <= len(DiffTruncatedNotice) {
		t.Fatalf("잘린 내용이 없음: %q", out)
	}
	if out[len(out)-len(DiffTruncatedNotice)-1] != '\n' {
		t.Errorf("잘린 직전 문자가 줄 경계가 아님: …%q", out[max(0, len(out)-80):])
	}
}

// 하위 디렉터리에서 실행해도 루트 파일의 diff가 나와야 한다(전역 제약).
func TestDiffFromSubdirectory(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.txt", "1\n")
	commitAll(t, "base")
	writeFile(t, "a.txt", "2\n")
	if err := os.MkdirAll("sub", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir("sub")

	out, err := Diff([]FileChange{{" M", "a.txt"}}, MaxDiffBytes)
	if err != nil {
		t.Fatalf("Diff 실패: %v", err)
	}
	if !strings.Contains(out, "a.txt") {
		t.Errorf("diff에 a.txt 없음:\n%s", out)
	}
}

// 지정 경로 중 실제 변경이 있는 것만 대상이 된다(PLAN 커밋 대상).
func TestPathTargetsOnlyChanged(t *testing.T) {
	initRepo(t)
	writeFile(t, "plan.md", "# plan\n")

	got, err := PathTargets([]string{"plan.md", "missing.md"})
	if err != nil {
		t.Fatalf("PathTargets 실패: %v", err)
	}
	want := []FileChange{{"??", "plan.md"}}
	if len(got) != len(want) {
		t.Fatalf("PathTargets = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("PathTargets[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

// 리뷰 Important 1 — rename은 원본 삭제분까지 stat에 포함되어야 한다.
func TestDiffStatRename(t *testing.T) {
	initRepo(t)
	writeFile(t, "old.txt", "one\ntwo\n")
	commitAll(t, "base")
	runGit(t, "mv", "old.txt", "new.txt")

	targets, err := BuildCommitTargets()
	if err != nil {
		t.Fatalf("BuildCommitTargets 실패: %v", err)
	}
	got, err := DiffStat(targets)
	if err != nil {
		t.Fatalf("DiffStat 실패: %v", err)
	}
	paths := map[string]bool{}
	for _, l := range got {
		paths[l.Path] = true
	}
	for _, want := range []string{"old.txt", "new.txt"} {
		if !paths[want] {
			t.Errorf("stat에 rename 원본/대상 %q 누락: %v", want, got)
		}
	}
}

// 리뷰 Important 1 — rename diff에 원본 삭제와 대상 추가가 모두 보여야 한다.
func TestDiffRenameShowsDeletion(t *testing.T) {
	initRepo(t)
	writeFile(t, "old.txt", "one\ntwo\n")
	commitAll(t, "base")
	runGit(t, "mv", "old.txt", "new.txt")

	targets, err := BuildCommitTargets()
	if err != nil {
		t.Fatalf("BuildCommitTargets 실패: %v", err)
	}
	out, err := Diff(targets, MaxDiffBytes)
	if err != nil {
		t.Fatalf("Diff 실패: %v", err)
	}
	for _, want := range []string{"rename from old.txt", "rename to new.txt"} {
		if !strings.Contains(out, want) {
			t.Errorf("diff에 %q 없음:\n%s", want, out)
		}
	}
}

// 리뷰 Minor 3 — tracked가 예산을 가득 채우고 새 파일이 이어져도 상한을 넘지 않는다.
func TestDiffMultipleBlocksRespectLimit(t *testing.T) {
	initRepo(t)
	writeFile(t, "a.txt", "base\n")
	commitAll(t, "base")
	var big strings.Builder
	for i := 0; i < 100; i++ {
		big.WriteString(strconv.Itoa(i) + "\n")
	}
	writeFile(t, "a.txt", big.String())
	writeFile(t, "b.txt", "fresh\n")

	out, err := Diff([]FileChange{{" M", "a.txt"}, {"??", "b.txt"}}, 200)
	if err != nil {
		t.Fatalf("Diff 실패: %v", err)
	}
	if len(out) > 200 {
		t.Errorf("diff 길이 = %d, want ≤ 200", len(out))
	}
	if !strings.HasSuffix(out, DiffTruncatedNotice) {
		t.Errorf("안내 문구로 끝나지 않음: …%q", out[max(0, len(out)-60):])
	}
}

// 리뷰 Minor 5 — 파일 본문에 절대경로 문자열이 있어도 그대로 표시되어야 한다.
func TestDiffUntrackedOnlyRewritesHeader(t *testing.T) {
	initRepo(t)
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	bodyPath := filepath.Join(root, "somewhere", "thing.txt")
	writeFile(t, "note.txt", "참조: "+bodyPath+"\n")

	out, err := diffUntracked(root, "note.txt")
	if err != nil {
		t.Fatalf("diffUntracked 실패: %v", err)
	}
	if !strings.Contains(out, bodyPath) {
		t.Errorf("본문의 절대경로가 치환됨:\n%s", out)
	}
	if strings.Contains(out, "+++ b"+bodyPath) {
		t.Errorf("헤더의 절대경로가 상대경로로 바뀌지 않음:\n%s", out)
	}
	if !strings.Contains(out, "+++ b/note.txt") {
		t.Errorf("헤더에 상대경로 없음:\n%s", out)
	}
}

// 커밋 대상이 없으면(런타임 산출물·민감 파일만 변경) BuildCommitTargets는
// 0건이다 — runCommitReview가 커밋 검토를 건너뛰는 판정 기준이다.
func TestBuildCommitTargetsEmpty(t *testing.T) {
	initRepo(t)
	writeFile(t, "base.txt", "base\n")
	commitAll(t, "initial")

	targets, err := BuildCommitTargets()
	if err != nil {
		t.Fatalf("BuildCommitTargets 실패: %v", err)
	}
	if len(targets) != 0 {
		t.Errorf("변경 없는 저장소 대상 = %v, want 0건", targets)
	}

	// 런타임 산출물만 변경된 저장소도 0건이다.
	if err := os.MkdirAll(".dev-flow/plans/20261216_abcdef0_TEMP", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, ".dev-flow/state.json", "{}\n")
	writeFile(t, ".dev-flow/plans/20261216_abcdef0_TEMP/stage1_TEMP.json", "{}\n")
	// 민감 파일만 변경된 저장소도 0건이다.
	writeFile(t, ".env", "SECRET=1\n")

	targets, err = BuildCommitTargets()
	if err != nil {
		t.Fatalf("BuildCommitTargets 실패: %v", err)
	}
	if len(targets) != 0 {
		t.Errorf("런타임·민감 파일만 변경된 대상 = %v, want 0건", targets)
	}

	// 대조: 커밋 대상 파일이 하나라도 있으면 1건이다.
	writeFile(t, "feature.txt", "x\n")
	targets, err = BuildCommitTargets()
	if err != nil {
		t.Fatalf("BuildCommitTargets 실패: %v", err)
	}
	if len(targets) != 1 || targets[0].Path != "feature.txt" {
		t.Errorf("대상 = %v, want feature.txt 1건", targets)
	}
}
