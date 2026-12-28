// Checkpoints within package git — a Git snapshot (ref) taken when work
// starts, plus rollback (P1-2).
//
// A checkpoint never touches the working tree. It pins the commit created by
// 'git stash create' (empty in a clean repository → HEAD is used) to a
// dedicated ref so GC cannot collect it, and records the list of untracked
// files at start time. Rollback runs only on an explicit user choice (the
// [작업 롤백] button).
package git

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Checkpoint는 작업 시작 시점의 Git 스냅샷이다(세션에 JSON으로 왕복).
type Checkpoint struct {
	// Ref는 스냅샷 커밋을 고정하는 refs/dev-flow/checkpoints/{taskID} 경로다.
	Ref string `json:"ref"`
	// Sha는 워킹 트리(+index) 상태를 담은 stash create 커밋(깨끗하면 HEAD).
	Sha string `json:"sha"`
	// IndexSha는 index 상태 커밋(stash 커밋의 두 번째 부모)이다.
	IndexSha string `json:"indexSha"`
	// Head는 체크포인트 시점의 HEAD다(Builder 커밋 롤백 기준).
	Head string `json:"head"`
	// Untracked는 시작 시점의 미추적 파일 목록이다(롤백 삭제 제외 목록).
	Untracked []string `json:"untracked,omitempty"`
}

// checkpointRefInvalid는 ref 이름에 쓸 수 없는 문자다(taskID 방어).
var checkpointRefInvalid = regexp.MustCompile(`[^a-zA-Z0-9_.\-]`)

// CreateCheckpoint는 taskID 기준 ref로 현재 상태(HEAD·index·워킹 트리·미추적
// 목록)의 스냅샷을 만든다. 커밋이 없는 저장소면 에러를 반환한다.
func CreateCheckpoint(taskID string) (Checkpoint, error) {
	headOut, err := runGitOutput("rev-parse", "HEAD")
	if err != nil {
		return Checkpoint{}, fmt.Errorf("체크포인트 생성 실패(HEAD 확인): %w", err)
	}
	head := strings.TrimSpace(headOut)

	// stash create: index+worktree 변경을 담은 커밋. 로컬 변경이 없으면 빈 출력.
	sha := ""
	if stashOut, err := runGitOutput("stash", "create"); err == nil {
		sha = strings.TrimSpace(stashOut)
	}
	indexSha := head
	if sha == "" {
		sha = head
	} else {
		idxOut, err := runGitOutput("rev-parse", sha+"^2")
		if err != nil {
			return Checkpoint{}, fmt.Errorf("체크포인트 생성 실패(index 커밋 확인): %w", err)
		}
		indexSha = strings.TrimSpace(idxOut)
	}

	safeID := checkpointRefInvalid.ReplaceAllString(taskID, "_")
	ref := fmt.Sprintf("refs/dev-flow/checkpoints/%s", safeID)
	if _, err := runGitOutput("update-ref", ref, sha); err != nil {
		return Checkpoint{}, fmt.Errorf("체크포인트 ref 갱신 실패(%s): %w", ref, err)
	}

	untracked, err := untrackedFiles()
	if err != nil {
		// 미추적 목록 실패는 ref를 정리하고 중단한다(롤백 정확성 보장).
		runGitOutput("update-ref", "-d", ref)
		return Checkpoint{}, fmt.Errorf("체크포인트 생성 실패(미추적 목록): %w", err)
	}

	return Checkpoint{Ref: ref, Sha: sha, IndexSha: indexSha, Head: head, Untracked: untracked}, nil
}

// untrackedFiles는 현재 미추적 파일 목록(-z, exclude-standard)을 반환한다.
func untrackedFiles() ([]string, error) {
	out, err := runGitOutput("ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			files = append(files, p)
		}
	}
	return files, nil
}

// RollbackCheckpoint는 체크포인트 시점으로 index·워킹 트리·HEAD를 되돌리고,
// 시작 후 새로 생긴 미추적 파일(.dev-flow/ 제외)을 삭제해 그 목록을 반환한다.
// 단계별 오류는 어느 단계까지 진행됐는지와 함께 감싸 반환한다.
func RollbackCheckpoint(cp Checkpoint) ([]string, error) {
	// (1) Builder가 커밋했으면 HEAD만 되돌린다(soft — index·워킹 트리 유지).
	if headOut, err := runGitOutput("rev-parse", "HEAD"); err == nil {
		if head := strings.TrimSpace(headOut); head != cp.Head {
			if _, err := runGitOutput("reset", "--soft", cp.Head); err != nil {
				return nil, fmt.Errorf("롤백 실패(HEAD reset 단계): %w", err)
			}
		}
	} else {
		return nil, fmt.Errorf("롤백 실패(HEAD 확인 단계): %w", err)
	}

	// (2) index를 체크포인트 시점으로 정확히 복원한다(체크포인트 이후 스테이징
	// 추가도 함께 사라진다).
	if _, err := runGitOutput("read-tree", cp.IndexSha); err != nil {
		return nil, fmt.Errorf("롤백 실패(index 복원 단계): %w", err)
	}

	// (3) 워킹 트리를 스냅샷 상태로 복원한다. .dev-flow/ 런타임 산출물은 제외.
	if _, err := runGitOutput("restore", "--source="+cp.Sha, "--worktree", "--",
		":(top)", ":(top,exclude).dev-flow"); err != nil {
		return nil, fmt.Errorf("롤백 실패(워킹 트리 복원 단계): %w", err)
	}

	// (4) 시작 목록에 없는 미추적 파일(.dev-flow/ 제외)을 삭제한다.
	current, err := untrackedFiles()
	if err != nil {
		return nil, fmt.Errorf("롤백 실패(미추적 확인 단계 — index·워킹 트리는 복원됨): %w", err)
	}
	start := make(map[string]bool, len(cp.Untracked))
	for _, p := range cp.Untracked {
		start[p] = true
	}
	var deleted []string
	for _, p := range current {
		if start[p] || strings.HasPrefix(p, ".dev-flow/") {
			continue
		}
		if err := removeFileQuiet(p); err == nil {
			deleted = append(deleted, p)
		}
	}

	// (5) ref 정리(롤백 완료 — 실패는 오류로 보고하되 롤백 자체는 유효).
	if _, err := runGitOutput("update-ref", "-d", cp.Ref); err != nil {
		return deleted, fmt.Errorf("롤백은 완료됐으나 ref 삭제 실패(%s): %w", cp.Ref, err)
	}
	return deleted, nil
}

// DropCheckpoint는 ref만 삭제한다(작업 완료 시 호출 — 워킹 트리 무변경).
func DropCheckpoint(cp Checkpoint) error {
	if _, err := runGitOutput("update-ref", "-d", cp.Ref); err != nil {
		return fmt.Errorf("체크포인트 ref 삭제 실패(%s): %w", cp.Ref, err)
	}
	return nil
}

// DiffStatAgainst는 sha 기준 'git diff --stat' 요약을 반환한다(롤백 제안 화면).
func DiffStatAgainst(sha string) (string, error) {
	out, err := runGitOutput("diff", "--stat", sha)
	if err != nil {
		return "", fmt.Errorf("diff --stat 실패: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// removeFileQuiet는 파일 삭제를 시도한다(없으면 조용히 성공 처리).
func removeFileQuiet(path string) error {
	err := os.Remove(path)
	if err != nil && os.IsNotExist(err) {
		return nil
	}
	return err
}

// PinCheckpoint points the ref at the snapshot commit again. It fails when the
// commit no longer exists.
func PinCheckpoint(cp Checkpoint) error {
	if _, err := runGitOutput("update-ref", cp.Ref, cp.Sha); err != nil {
		return fmt.Errorf("checkpoint snapshot is gone (%s): %w", cp.Ref, err)
	}
	return nil
}
