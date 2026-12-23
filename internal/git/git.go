// Package git provides services that safely perform the pipeline's Git work
// (commit review, explicit staging, pre-push validation). Every function
// invokes the git CLI via exec.Command and returns structured results.
package git

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// FileChange는 'git status --short' 파싱 결과 한 줄이다.
// Status는 두 글자 상태 코드("??", " M", "A " 등)를 그대로 보존한다.
type FileChange struct {
	Status string
	Path   string
}

// DefaultSensitivePatterns는 커밋에서 기본 차단하는 민감 파일 패턴이다.
func DefaultSensitivePatterns() []string {
	return []string{
		".env",
		".env.*",
		"*.env",
		"*.pem",
		"*.key",
		"id_rsa*",
		"*.p12",
		"*.pfx",
		"*.secret",
		"credentials*.json",
		"service-account*.json",
	}
}

// runGitOutput는 git 하위 명령을 실행하고 표준 출력을 반환한다.
// 실패 시 표준 에러를 포함한 에러를 반환한다.
func runGitOutput(args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("git", args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s 실패: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

// StatusShort는 커밋 대상 검토용 변경 파일 목록을 반환한다
// (미추적 + 수정 + staged 포함).
//
// `--porcelain=v1 -z --untracked-files=all`로 조회한다:
//   - untracked-files=all은 신규 디렉터리를 파일 단위로 확장한다 — 디렉터리
//     축약("?? config/")는 `git add config/`가 내부 민감 파일까지 스테이징하는
//     우회 경로가 되므로 허용하지 않는다.
//   - -z(NUL 구분)는 공백/비ASCII 파일명의 인용·이스케이프를 피한다.
//   - rename/copy 엔트리는 "대상경로 NUL 원본경로" 2필드다. 대상 경로와 함께
//     원본 경로도 삭제 엔트리로 반환해 diff·stat이 실제 커밋 대상(삭제+추가)과 같게 한다.
func StatusShort() ([]FileChange, error) {
	out, err := runGitOutput("status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}

	fields := strings.Split(out, "\x00")
	var changes []FileChange
	for i := 0; i < len(fields); i++ {
		entry := fields[i]
		if entry == "" {
			continue
		}
		if len(entry) < 3 {
			continue
		}
		status := entry[:2]
		path := entry[3:]
		// R/C는 "대상 NUL 원본" 2필드다. 대상 경로(추가)와 함께 원본 경로도
		// 반환해야 diff·stat이 실제 커밋 대상의 삭제분까지 보여준다(문서 18 실패 기준).
		// 원본은 HEAD에 있던 경로이므로 "D "로 표시한다(copy는 원본이 남지만
		// pathspec에 포함해 copy 유사도 표시가 깨지지 않게 한다).
		if status[0] == 'R' || status[0] == 'C' {
			i++
			if i < len(fields) && fields[i] != "" {
				changes = append(changes, FileChange{Status: "D ", Path: fields[i]})
			}
		}
		changes = append(changes, FileChange{Status: status, Path: path})
	}
	return changes, nil
}

// DetectSensitive는 changes 중 민감 패턴에 해당하는 파일을 반환한다.
// 패턴 매칭은 filepath.Match 기반이며 파일 이름(베이스명)과 전체 경로에
// 모두 적용한다. 재귀 ** 패턴은 지원하지 않는다(현 구조는 루트 수준 위주).
func DetectSensitive(changes []FileChange, patterns []string) []FileChange {
	var detected []FileChange
	for _, c := range changes {
		base := filepath.Base(c.Path)
		for _, p := range patterns {
			matched, _ := filepath.Match(p, base)
			if !matched {
				matched, _ = filepath.Match(p, c.Path)
			}
			if matched {
				detected = append(detected, c)
				break
			}
		}
	}
	return detected
}

// StageFiles는 지정 파일만 명시적으로 스테이징한다. 'git add .'와 달리
// 지정되지 않은 파일은 건드리지 않으며, 사용자가 이미 stage한 내용도
// 그대로 유지된다.
func StageFiles(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	args := append([]string{"add", "--"}, paths...)
	_, err := runGitOutput(args...)
	return err
}

// StagedFiles는 현재 인덱스에 올라간 파일 목록을 반환한다.
// 커밋 전 민감 파일 재검사(사용자가 미리 stage한 파일 포함)에 사용한다.
func StagedFiles() ([]string, error) {
	out, err := runGitOutput("diff", "--cached", "--name-only", "-z")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

// Commit은 커밋을 실행하고 커밋 해시를 반환한다.
func Commit(message string) (string, error) {
	if _, err := runGitOutput("commit", "-m", message); err != nil {
		return "", err
	}
	hash, err := runGitOutput("rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(hash), nil
}

// ValidatePushReadiness는 push 실행 가능 여부를 사전 검사한다.
// origin 원격 저장소 존재, 현재 브랜치 확인(detached HEAD 아님), upstream
// 추적 브랜치 존재를 순서대로 검사하고, 실패 사유를 에러 메시지로 반환한다.
func ValidatePushReadiness() error {
	if _, err := runGitOutput("remote", "get-url", "origin"); err != nil {
		return fmt.Errorf("push 불가: origin 원격 저장소가 없습니다 — %w", err)
	}

	out, err := runGitOutput("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return fmt.Errorf("push 불가: 현재 브랜치를 확인할 수 없습니다 (detached HEAD 상태일 수 있음)")
	}
	branch := strings.TrimSpace(out)

	if _, err := runGitOutput("rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err != nil {
		return fmt.Errorf("push 불가: 브랜치 %s에 upstream 추적 브랜치가 없습니다 (git push -u origin %s로 설정 가능)", branch, branch)
	}

	return nil
}

// AheadOfUpstream returns the number of local commits ahead of the upstream
// tracking branch (@{u}). It returns (0, nil) when there is no upstream (which
// also covers a missing origin remote) so callers can treat that as "nothing
// waiting to push" instead of an error; only a git command that itself fails
// (with an upstream configured) returns an error.
func AheadOfUpstream() (int, error) {
	if _, err := runGitOutput("rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err != nil {
		return 0, nil
	}
	out, err := runGitOutput("rev-list", "--count", "@{u}..HEAD")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("git rev-list --count @{u}..HEAD 결과 파싱 실패: %w", err)
	}
	return n, nil
}
