// Package git — computing the diff·stat of commit candidates (doc 18:
// commit review diff view and message editing).
//
// The diff·stat targets always share the same filter as the "actual commit
// targets" (sensitive files and runtime artifacts excluded, PLAN at its
// specified path), and the baseline is HEAD (not the checkpoint — a commit
// may also include user changes beyond the Builder's). The user's index is
// never modified: only read-only git commands are used, and new files are
// represented with `git diff --no-index /dev/null <file>` (exit 1 is a
// normal exit meaning "differences exist").
package git

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// MaxDiffBytes는 화면에 보여줄 diff의 최대 바이트 수다(초과 시 라인 경계에서 절단).
const MaxDiffBytes = 200_000

// DiffTruncatedNotice는 diff 절단 시 마지막 줄에 붙는 안내 문구다.
const DiffTruncatedNotice = "… 이하 생략 — 터미널에서 git diff로 확인"

// StatLine은 커밋 대상 파일 하나의 변경 요약이다.
type StatLine struct {
	Path    string
	Added   int
	Deleted int
	Binary  bool
}

// commitTargets는 민감 파일·런타임 산출물을 제외한 커밋 대상 목록을 순서 유지로
// 반환한다. ExecuteCommit과 diff·stat이 같은 필터를 쓰도록 단일 출처로 둔다.
func commitTargets(changes []FileChange, sensitive map[string]bool) []FileChange {
	var out []FileChange
	for _, c := range changes {
		if sensitive[c.Path] || IsRuntimeArtifact(c.Path) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// BuildCommitTargets는 BUILD 커밋의 실제 대상을 반환한다
// (StatusShort + 민감 감지 + 런타임 산출물 제외).
func BuildCommitTargets() ([]FileChange, error) {
	changes, err := StatusShort()
	if err != nil {
		return nil, err
	}
	sensitive := DetectSensitive(changes, DefaultSensitivePatterns())
	sensitiveSet := make(map[string]bool, len(sensitive))
	for _, s := range sensitive {
		sensitiveSet[s.Path] = true
	}
	return commitTargets(changes, sensitiveSet), nil
}

// PathTargets는 지정 경로(현재 디렉터리 기준) 중 실제 변경이 있는 것만
// 반환한다(PLAN 커밋 대상 계산과 동일한 규칙).
func PathTargets(paths []string) ([]FileChange, error) {
	rel, _, err := repoRelPaths(paths)
	if err != nil {
		return nil, err
	}
	changes, err := StatusShort()
	if err != nil {
		return nil, err
	}
	want := make(map[string]bool, len(rel))
	for _, p := range rel {
		want[p] = true
	}
	var targets []FileChange
	for _, c := range changes {
		if want[c.Path] {
			targets = append(targets, c)
		}
	}
	return targets, nil
}

// runGitExit1OK는 exit code 1을 정상으로 허용하는 git 실행 함수다.
// `--no-index` diff(차이 있음=1)와 `rev-parse --verify -q HEAD`(HEAD 부재=1)에 쓴다.
func runGitExit1OK(args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("git", args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return stdout.String(), nil
	}
	msg := strings.TrimSpace(stderr.String())
	if msg == "" {
		msg = err.Error()
	}
	return "", fmt.Errorf("git %s 실패: %s", strings.Join(args, " "), msg)
}

// hasHead는 저장소에 커밋이 있는지(HEAD 존재) 확인한다. 첫 커밋 전이면 false.
func hasHead() (bool, error) {
	out, err := runGitExit1OK("rev-parse", "--verify", "-q", "HEAD")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// repoRoot는 저장소 루트 절대경로를 반환한다(새 파일 직접 읽기용).
func repoRoot() (string, error) {
	out, err := runGitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// splitTracked는 대상을 HEAD 대비 diff로 표현 가능한 tracked 목록과 직접 읽어야
// 하는 새 파일 목록으로 나눈다. HEAD가 없으면 전부 새 파일로 처리한다.
func splitTracked(targets []FileChange) (trackedPaths []string, fresh []FileChange, err error) {
	head, err := hasHead()
	if err != nil {
		return nil, nil, err
	}
	for _, c := range targets {
		if head && c.Status != "??" {
			trackedPaths = append(trackedPaths, c.Path)
		} else {
			fresh = append(fresh, c)
		}
	}
	return trackedPaths, fresh, nil
}

// DiffStat는 커밋 대상 각 파일의 추가·삭제 줄 수를 계산한다(Path 정렬).
// tracked는 `git diff HEAD --numstat -z`(바이너리는 "-"), 새 파일은 파일을 직접
// 읽어 센다(앞 8000바이트에 NUL이 있으면 바이너리).
func DiffStat(targets []FileChange) ([]StatLine, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	tracked, fresh, err := splitTracked(targets)
	if err != nil {
		return nil, err
	}
	out := make([]StatLine, 0, len(targets))
	if len(tracked) > 0 {
		args := append([]string{"diff", "HEAD", "--numstat", "-z", "--"}, topPathspecs(tracked)...)
		text, err := runGitOutput(args...)
		if err != nil {
			return nil, err
		}
		fields := strings.Split(text, "\x00")
		for i := 0; i < len(fields); i++ {
			entry := fields[i]
			if entry == "" {
				continue
			}
			parts := strings.SplitN(entry, "\t", 3)
			if len(parts) != 3 {
				continue
			}
			line := StatLine{}
			if parts[0] == "-" || parts[1] == "-" {
				line.Binary = true
			} else {
				line.Added, _ = strconv.Atoi(parts[0])
				line.Deleted, _ = strconv.Atoi(parts[1])
			}
			// rename/copy는 "추가\t삭제\t\0원본\0대상\0" 3필드다 — 원본과 대상을
			// 모두stat에 넣어 삭제분이 사라지지 않게 한다(리뷰 Important 1).
			if parts[2] == "" && i+2 < len(fields) && fields[i+1] != "" && fields[i+2] != "" {
				line.Path = fields[i+1]
				out = append(out, line)
				out = append(out, StatLine{Path: fields[i+2]})
				i += 2
				continue
			}
			line.Path = parts[2]
			out = append(out, line)
		}
	}
	if len(fresh) > 0 {
		root, err := repoRoot()
		if err != nil {
			return nil, err
		}
		for _, c := range fresh {
			line, err := statUntracked(root, c.Path)
			if err != nil {
				return nil, err
			}
			out = append(out, line)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// statUntracked는 새 파일의 줄 수(또는 바이너리 여부)를 센다.
func statUntracked(root, relPath string) (StatLine, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relPath)))
	if err != nil {
		return StatLine{}, err
	}
	head := data
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return StatLine{Path: relPath, Binary: true}, nil
	}
	return StatLine{Path: relPath, Added: countLines(data)}, nil
}

// countLines는 개행 없는 마지막 줄도 1줄로 센다.
func countLines(data []byte) int {
	n := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	return n
}

// FormatStat는 stat 줄들을 로그에 붙일 문자열로 만든다(순수 함수).
// 화살표는 U+2212(−)를 쓴다.
func FormatStat(lines []StatLine) []string {
	if len(lines) == 0 {
		return nil
	}
	out := make([]string, 0, len(lines)+1)
	totalAdded, totalDeleted := 0, 0
	for _, l := range lines {
		if l.Binary {
			out = append(out, fmt.Sprintf("   %s | Binary", l.Path))
			continue
		}
		totalAdded += l.Added
		totalDeleted += l.Deleted
		out = append(out, fmt.Sprintf("   %s | +%d −%d", l.Path, l.Added, l.Deleted))
	}
	out = append(out, fmt.Sprintf("%d files changed, +%d −%d", len(lines), totalAdded, totalDeleted))
	return out
}

// Diff는 커밋 대상 전체의 통합 diff를 반환한다(HEAD 기준, --no-color,
// 최대 maxBytes — 초과 시 라인 경계에서 잘라 안내 문구로 마무리).
func Diff(targets []FileChange, maxBytes int) (string, error) {
	var b strings.Builder
	truncated := false
	tracked, fresh, err := splitTracked(targets)
	if err != nil {
		return "", err
	}
	if len(tracked) > 0 {
		args := append([]string{"diff", "HEAD", "--no-color", "--"}, topPathspecs(tracked)...)
		out, err := runGitOutput(args...)
		if err != nil {
			return "", err
		}
		appendDiffBlock(&b, out, maxBytes, &truncated)
	}
	if len(fresh) > 0 && !truncated {
		root, err := repoRoot()
		if err != nil {
			return "", err
		}
		for _, c := range fresh {
			out, err := diffUntracked(root, c.Path)
			if err != nil {
				return "", err
			}
			appendDiffBlock(&b, out, maxBytes, &truncated)
			if truncated {
				break
			}
		}
	}
	return finishDiff(b.String(), maxBytes, truncated), nil
}

// diffUntracked는 새 파일 하나의 diff를 /dev/null 비교로 만든다(index 불변).
// 헤더에 나오는 절대경로는 루트 상대 경로로 되돌린다 — 파일 본문에 같은 문자열이
// 있어도 치환하지 않도록 헤더 라인에서만 바꾼다(리뷰 지적).
func diffUntracked(root, relPath string) (string, error) {
	abs := filepath.Join(root, filepath.FromSlash(relPath))
	out, err := runGitExit1OK("diff", "--no-index", "--no-color", "/dev/null", abs)
	if err != nil {
		return "", err
	}
	lines := strings.Split(out, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "diff --git ") || strings.HasPrefix(line, "--- ") ||
			strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "Binary files ") {
			// git은 헤더에 "b<절대경로>"를 쓴다 — "/"까지 포함해 치환해야
			// "b상대경로"가 아니라 "b/상대경로"가 된다.
			lines[i] = strings.ReplaceAll(line, abs, "/"+relPath)
		}
	}
	return strings.Join(lines, "\n"), nil
}

// appendDiffBlock은 maxBytes 예산 안에서 블록을 누적한다. 예산을 넘으면 잘라낸 뒤
// truncated를 세워 이후 블록을 생략한다. 안내 문구는 Diff에서 한 번만 붙이므로
// 여러 블록이 붙어도 최종 길이가 maxBytes를 넘지 않는다(리뷰 지적).
func appendDiffBlock(b *strings.Builder, block string, maxBytes int, truncated *bool) {
	if *truncated || block == "" {
		return
	}
	if b.Len()+len(block) <= maxBytes {
		b.WriteString(block)
		return
	}
	if available := maxBytes - b.Len(); available > 0 {
		cut := block[:available]
		if idx := strings.LastIndexByte(cut, '\n'); idx >= 0 {
			b.WriteString(cut[:idx+1])
		}
	}
	*truncated = true
}

// finishDiff는 절단 플래그가 있으면 안내 문구가 들어갈 공간을 확보해 다시 자르고
// 한 번만 안내를 붙인다. 블록 수와 무관하게 최종 길이 ≤ maxBytes를 보장한다.
func finishDiff(text string, maxBytes int, truncated bool) string {
	if !truncated {
		return text
	}
	budget := maxBytes - len(DiffTruncatedNotice) - 1
	if budget < 0 {
		return DiffTruncatedNotice
	}
	if len(text) > budget {
		text = text[:budget]
		if idx := strings.LastIndexByte(text, '\n'); idx >= 0 {
			text = text[:idx+1]
		} else {
			text = ""
		}
	}
	return text + DiffTruncatedNotice
}
