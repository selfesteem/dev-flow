// protect.go — the cleanup protection set (ProtectSet) and collection of
// session-referenced paths.
// Protection rule (plan T2): execution log paths and plan paths referenced
// by the state.json session, plus the currentLogFile the current process is
// writing, are never deleted under any circumstances.
package housekeeping

import (
	"path/filepath"

	"github.com/selfesteem/dev-flow/internal/session"
)

// ProtectSet은 정리 대상에서 무조건 제외할 파일 절대 경로 집합이다.
// nil 수신자는 빈 집합으로 동작한다.
type ProtectSet struct {
	root  string
	paths map[string]bool
}

// NewProtectSet은 root 기준으로 paths(루트 상대 또는 절대)를 정규화해
// 보호 집합을 만든다.
func NewProtectSet(root string, paths ...string) *ProtectSet {
	p := &ProtectSet{root: absRoot(root), paths: make(map[string]bool, len(paths))}
	for _, path := range paths {
		p.Add(path)
	}
	return p
}

// Root는 보호 집합의 기준 루트(절대 경로)다.
func (p *ProtectSet) Root() string {
	if p == nil {
		return ""
	}
	return p.root
}

// Add는 path(루트 상대 또는 절대)를 보호 집합에 추가한다.
func (p *ProtectSet) Add(path string) {
	if p == nil || path == "" {
		return
	}
	abs := path
	if !filepath.IsAbs(path) {
		abs = filepath.Join(p.root, path)
	}
	p.paths[filepath.Clean(abs)] = true
}

// Has는 절대 경로 abs가 보호 중인지 반환한다. 보호 경로 자신이거나 보호 경로(폴더) 아래면 참이다
// (세션 업무 폴더처럼 폴더 전체를 보호하는 경우 — 파일 경로는 다른 경로의 조상이 될 수 없다).
func (p *ProtectSet) Has(abs string) bool {
	if p == nil {
		return false
	}
	abs = filepath.Clean(abs)
	if p.paths[abs] {
		return true
	}
	for path := range p.paths {
		if withinDir(path, abs) {
			return true
		}
	}
	return false
}

// HasUnder는 dir 자신이나 그 아래에 보호 경로가 하나라도 있으면 참이다
// (폴더 단위 삭제 전 검사 — 폴더 안 보호 파일을 함께 지우지 않는다).
func (p *ProtectSet) HasUnder(dir string) bool {
	if p == nil {
		return false
	}
	dir = filepath.Clean(dir)
	for path := range p.paths {
		if withinDir(dir, path) {
			return true
		}
	}
	return false
}

// ProtectPathsFromSession은 세션 상태(.dev-flow/state.json)가 참조하는
// 실행 로그·기획서 경로를 돌려준다. 진행 중이거나 복구 대기 중인 세션의
// 파일은 정리 대상에서 제외해야 한다(기획서 보호 규칙).
//   - Filename: 현재 작업의 기획서(TEMP 포함)
//   - Executions[].LogFile: 기록된 실행 원문 로그
//   - AttachedPlan.Path: BUILD 모드에서 첨부한 기획서
//   - Work.Dir: 진행 중인 업무 폴더(폴더 전체 — ProtectSet.Has가 접두 비교한다)
func ProtectPathsFromSession(s session.Session) []string {
	var paths []string
	if s.Filename != "" {
		paths = append(paths, s.Filename)
	}
	if s.Work != nil && s.Work.Dir != "" {
		paths = append(paths, s.Work.Dir)
	}
	if s.AttachedPlan != nil && s.AttachedPlan.Path != "" {
		paths = append(paths, s.AttachedPlan.Path)
	}
	for _, ex := range s.Executions {
		if ex.LogFile != "" {
			paths = append(paths, ex.LogFile)
		}
	}
	return paths
}

// ProtectPathsFromSuspended collects the same paths for every task that was
// stopped and can still be continued.
func ProtectPathsFromSuspended(root string) []string {
	var paths []string
	for _, s := range session.ListSuspended(root) {
		paths = append(paths, ProtectPathsFromSession(s)...)
	}
	return paths
}
