// Package housekeeping is the cleanup engine for .dev-flow runtime
// artifacts.
//
// Design (plan T2): planning (Plan) and applying (Apply) are separated.
// Plan deletes nothing, so it doubles as the preview (`dev-flow clean`) and
// as a test fixture. Only regenerable runtime artifacts are cleaned —
// execution logs under logs/executions ({id}.log + {id}.log.display,
// including curator logs), orphaned TEMP plans and *.raw.txt dumps
// (including those inside work folders), expired TEMP work folders (whole
// folders), and rotation of dev-flow-error.log. Commit targets (completed
// plans, _RESULT.json, work.json, PLAN.md), knowledge.db*, config.json,
// mode, state.json, sessions/, and events.jsonl are excluded from
// enumeration.
//
// Protection rules (constraints): git-tracked files are always excluded
// (outside a git repository the check is skipped). Files referenced by
// in-progress or recovery-pending sessions and the execution log the
// current process is writing are protected via ProtectSet. Symlinks are
// not followed. Target paths that escape .dev-flow are rejected.
package housekeeping

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
)

// 정리 대상 분류(미리보기·보고 단위).
const (
	// CategoryExecutions은 에이전트 실행 원문 로그({id}.log + .log.display)다.
	CategoryExecutions = "executions"
	// CategoryCurator은 지식 큐레이터 실행 원문 로그(curator_{시각}.log)다.
	CategoryCurator = "curator"
	// CategoryTempPlan은 버려진 TEMP 기획서(AI_PLAN_*_TEMP.json, PLAN_*_TEMP.md,
	// 업무 폴더의 stage{K}_TEMP.json·PLAN_TEMP.md)와 TEMP 업무 폴더(폴더 단위 항목)다.
	CategoryTempPlan = "temp-plan"
	// CategoryRawDump은 TEMP 기획서 원문 보존 덤프(*.raw.txt)다.
	CategoryRawDump = "raw"
)

// 삭제 사유(기획서: 기간·개수·용량 기준).
const (
	reasonAge   = "age"
	reasonCount = "count"
	reasonTotal = "total"
)

// StartupInterval은 시작 시 자동 정리의 최소 간격이다(하루 1회).
const StartupInterval = 24 * time.Hour

// CleanupItem은 삭제 대상 파일 하나다.
type CleanupItem struct {
	// Path는 프로젝트 루트 기준 상대 경로다('/' 구분 — git 경로 형식과 같다).
	Path     string
	Category string
	// Reason은 삭제 사유다("age"|"count"|"total").
	Reason  string
	Size    int64
	ModTime time.Time
	// Dir는 폴더 단위 항목(기간이 지난 TEMP 업무 폴더)이다 — Apply가 폴더째 지운다.
	// Size는 폴더 안 파일 합계, ModTime은 폴더와 그 안 파일 중 가장 최근 시각이다.
	Dir bool
}

// CleanupPlan은 한 번의 정리 계획이다. Plan은 파일 시스템을 변경하지 않는다.
type CleanupPlan struct {
	// Root는 프로젝트 루트 절대 경로다.
	Root string
	// Items는 삭제 대상 파일 목록다(경로 오름차순).
	Items []CleanupItem
	// RotateErrorLog는 dev-flow-error.log가 상한을 넘어 .1로 회전할 대상임을 뜻한다.
	RotateErrorLog bool
	// ErrorLogSize는 회전 대상 에러 로그의 현재 크기다.
	ErrorLogSize int64
}

// ItemError는 항목 하나의 삭제(또는 회전) 실패다.
type ItemError struct {
	Path string
	Err  error
}

// Report는 Apply의 실행 결과다. 삭제 실패는 항목별로 Errors에 모이고
// 나머지는 계속 처리한다(기획서: 부분 실패 허용).
type Report struct {
	Deleted         []CleanupItem
	Bytes           int64
	Errors          []ItemError
	RotatedErrorLog bool
}

// Count는 category에 해당하는 삭제 성공 파일 수다.
func (r Report) Count(category string) int {
	n := 0
	for _, it := range r.Deleted {
		if it.Category == category {
			n++
		}
	}
	return n
}

// Size는 category에 해당하는 삭제 성공 바이트 합계다.
func (r Report) Size(category string) int64 {
	var n int64
	for _, it := range r.Deleted {
		if it.Category == category {
			n += it.Size
		}
	}
	return n
}

// MB는 바이트 상수 계산용 헬퍼다.
func mb(n int) int64 { return int64(n) << 20 }

// FormatBytes는 사람이 읽는 크기 표기다(cleancli 미리보기·TUI 안내 공용).
func FormatBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// Plan은 root 프로젝트의 정리 계획을 수립한다. cfg는 config.NormalizeRetention
// 을 거친 값이어야 하지만, KeepRecent<=0은 여기서도 최소 1로 보정한다.
// protect는 nil이면 빈 집합이다. Enabled/OnStartup 정책 플래그는 여기서
// 보지 않는다 — 시작 시 자동 실행 여부는 호출자(main)가 판단한다.
func Plan(root string, cfg config.RetentionConfig, now time.Time, protect *ProtectSet) (CleanupPlan, error) {
	root = absRoot(root)
	plan := CleanupPlan{Root: root}
	tracked := trackedFiles(root)

	units, err := scanExecutions(root)
	if err != nil {
		return plan, err
	}
	items, err := executionsTargets(root, units, cfg, now, protect, tracked)
	if err != nil {
		return plan, err
	}
	plan.Items = append(plan.Items, items...)

	planItems, err := scanPlans(root, cfg, now, protect, tracked)
	if err != nil {
		return plan, err
	}
	plan.Items = append(plan.Items, planItems...)

	sort.Slice(plan.Items, func(i, j int) bool { return plan.Items[i].Path < plan.Items[j].Path })

	plan.RotateErrorLog, plan.ErrorLogSize = errorLogState(root, cfg)
	return plan, nil
}

// Apply는 계획을 실행한다. 항목 삭제 실패·회전 실패는 Report.Errors에 모으고
// 나머지는 계속 처리한다. 계획 항목 경로가 .dev-flow 밖이면 거부한다(이중 방어).
func Apply(plan CleanupPlan) (Report, error) {
	var rep Report
	if plan.Root == "" {
		return rep, fmt.Errorf("정리 계획에 루트가 없다")
	}
	dataDir := filepath.Join(plan.Root, config.DataDir)
	for _, it := range plan.Items {
		abs := filepath.Join(plan.Root, filepath.FromSlash(it.Path))
		if !withinDir(dataDir, abs) {
			rep.Errors = append(rep.Errors, ItemError{Path: it.Path,
				Err: fmt.Errorf("경로가 .dev-flow 밖이다(경로 탈출 거부)")})
			continue
		}
		if it.Dir {
			if err := removeTempWorkDir(plan.Root, abs); err != nil {
				rep.Errors = append(rep.Errors, ItemError{Path: it.Path, Err: err})
				continue
			}
		} else if err := os.Remove(abs); err != nil {
			rep.Errors = append(rep.Errors, ItemError{Path: it.Path, Err: err})
			continue
		}
		rep.Deleted = append(rep.Deleted, it)
		rep.Bytes += it.Size
	}
	if plan.RotateErrorLog {
		path := errorLogPath(plan.Root)
		if err := rotateBackup(path); err != nil {
			rep.Errors = append(rep.Errors, ItemError{Path: relSlash(plan.Root, path), Err: err})
		} else {
			rep.RotatedErrorLog = true
		}
	}
	return rep, nil
}

// removeTempWorkDir은 폴더 단위 항목을 지운다. 이중 방어로 plans/ 바로 아래의 TEMP 업무 폴더
// 이름이고 심볼릭 링크가 아닌 실제 디렉터리이며 안에 확정 파일이 없을 때만 RemoveAll 한다.
func removeTempWorkDir(root, abs string) error {
	plansDir := filepath.Join(root, config.DataDir, "plans")
	if filepath.Dir(filepath.Clean(abs)) != plansDir || !agent.IsTempWorkDir(abs) {
		return fmt.Errorf("TEMP 업무 폴더가 아니다(폴더 삭제 거부)")
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("디렉터리가 아니다(심볼릭 링크 등 — 폴더 삭제 거부)")
	}
	// Plan 이후 폴더 상태가 바뀌었을 수 있으므로 삭제 직전에 다시 확인한다(TOCTOU 방지) —
	// 확정 파일 등장과 중단(재개 가능) 업무 전환 모두 거부한다.
	if _, ok := agent.ResumableTempWork(abs); ok {
		return fmt.Errorf("중단(재개 가능) TEMP 업무 폴더다(폴더 삭제 거부)")
	}
	if !agent.TempWorkDirDisposable(abs) {
		return fmt.Errorf("TEMP 업무 폴더에 확정 파일이 있다(폴더 삭제 거부)")
	}
	return os.RemoveAll(abs)
}

// rotateBackup은 path를 path+".1"로 옮긴다(백업 1개 방식 — 이전 백업은
// 덮어쓴다. events.jsonl 회전과 같은 규칙).
func rotateBackup(path string) error {
	_ = os.Remove(path + ".1")
	return os.Rename(path, path+".1")
}

// withinDir은 target이 dir 안(또는 dir 자신)인지 반환한다.
func withinDir(dir, target string) bool {
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// execUnit은 실행 로그 한 단위다. {id}.log와 {id}.log.display를 묶고
// curator_{시각}.log 단일 파일도 같은 규칙으로 다룬다.
type execUnit struct {
	// key는 단위 기준 파일 이름({stem}.log)이다.
	key     string
	display string // .log.display 파일 이름(없으면 "")
	size    int64
	modTime time.Time // 기준(.log) 파일의 mtime
	abs     string    // 기준 파일 절대 경로
	dAbs    string    // display 파일 절대 경로("" = 없음)
	info    fs.FileInfo
	dInfo   fs.FileInfo
}

// scanExecutions은 logs/executions 디렉터리의 로그 유닛을 수집한다.
// 디렉터리가 없으면 빈 결과다. 심볼릭 링크·비정규 파일은 건너뛴다.
func scanExecutions(root string) ([]execUnit, error) {
	dir := filepath.Join(root, config.DataDir, "logs", "executions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("실행 로그 디렉터리 조회 실패: %w", err)
	}

	byKey := map[string]*execUnit{}
	var order []string
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink != 0 || !e.Type().IsRegular() {
			continue // 심볼릭 링크는 따라가지 않는다
		}
		base := e.Name()
		key := base
		isDisplay := strings.HasSuffix(base, ".display")
		switch {
		case isDisplay:
			if !strings.HasSuffix(base, ".log.display") {
				continue
			}
			key = strings.TrimSuffix(base, ".display")
		case strings.HasSuffix(base, ".log"):
			// 기준 파일
		default:
			continue // 관리 대상이 아닌 파일
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		u := byKey[key]
		if u == nil {
			u = &execUnit{key: key}
			byKey[key] = u
			order = append(order, key)
		}
		if isDisplay {
			u.dInfo = info
			u.dAbs = filepath.Join(dir, base)
		} else {
			u.info = info
			u.abs = filepath.Join(dir, base)
		}
	}

	units := make([]execUnit, 0, len(order))
	for _, key := range order {
		u := byKey[key]
		// 고아 .display(기준 .log 없음)도 유닛으로 취급한다 — 기준 정보는
		// display 파일로 대신한다(쌍 규칙: 있는 파일만 함께 지운다).
		baseInfo, baseAbs := u.info, u.abs
		if baseInfo == nil {
			baseInfo, baseAbs = u.dInfo, u.dAbs
		}
		if baseInfo == nil {
			continue
		}
		units = append(units, execUnit{
			key:     key,
			display: u.dAbs,
			size:    sizeOf(u.info) + sizeOf(u.dInfo),
			modTime: baseInfo.ModTime(),
			abs:     baseAbs,
			dAbs:    u.dAbs,
			info:    u.info,
			dInfo:   u.dInfo,
		})
	}
	// mtime 최신순(내림차순) — 정렬이 곧 순위다.
	sort.SliceStable(units, func(i, j int) bool { return units[i].modTime.After(units[j].modTime) })
	return units, nil
}

func sizeOf(info fs.FileInfo) int64 {
	if info == nil {
		return 0
	}
	return info.Size()
}

// unitProtected는 유닛의 어떤 파일이라도 보호 집합·git 추적 중이면 참이다
// (쌍 규칙: 일부만 지우는 상태를 만들지 않는다).
func unitProtected(u execUnit, protect *ProtectSet, tracked map[string]bool, root string) bool {
	for _, abs := range []string{u.abs, u.dAbs} {
		if abs == "" {
			continue
		}
		if protect.Has(abs) {
			return true
		}
		if tracked[relSlash(root, abs)] {
			return true
		}
	}
	return false
}

// executionsTargets은 실행 로그 유닛에 보존 정책(KeepRecent·기간·개수·
// 용량)을 적용해 삭제 대상 항목을 만든다.
func executionsTargets(root string, units []execUnit, cfg config.RetentionConfig, now time.Time, protect *ProtectSet, tracked map[string]bool) ([]CleanupItem, error) {
	keep := cfg.Executions.KeepRecent
	if keep < 1 {
		keep = 1 // 직전 실행 로그 보호(최소 1)
	}
	marked := make([]bool, len(units))
	reasons := make([]string, len(units))
	skip := make([]bool, len(units)) // 보호·추적으로 제외된 유닛
	for i, u := range units {
		if unitProtected(u, protect, tracked, root) {
			skip[i] = true
		}
	}

	// 1) 개수·기간 기준 — 보호 recent를 제외한 나머지에 적용.
	for i := keep; i < len(units); i++ {
		if skip[i] {
			continue
		}
		switch {
		case cfg.Executions.MaxCount > 0 && i >= cfg.Executions.MaxCount:
			marked[i], reasons[i] = true, reasonCount
		case cfg.Executions.MaxAgeDays > 0 && now.Sub(units[i].modTime) > time.Duration(cfg.Executions.MaxAgeDays)*24*time.Hour:
			marked[i], reasons[i] = true, reasonAge
		}
	}

	// 2) 용량 기준 — 총용량(전체 유닛 합계)이 상한을 넘으면 오래된 것부터.
	if cfg.Executions.MaxTotalMB > 0 {
		var total int64
		for _, u := range units {
			total += u.size
		}
		if limit := mb(cfg.Executions.MaxTotalMB); total > limit {
			for i := len(units) - 1; i >= keep; i-- { // 오래된 것부터
				if total <= limit {
					break
				}
				if skip[i] {
					continue // 지울 수 없는 보호 유닛은 용량 감소에도 반영하지 않는다
				}
				total -= units[i].size
				marked[i] = true
				if reasons[i] == "" {
					reasons[i] = reasonTotal
				}
			}
		}
	}

	var items []CleanupItem
	for i, u := range units {
		if !marked[i] {
			continue
		}
		if u.info != nil {
			items = append(items, CleanupItem{
				Path: relSlash(root, u.abs), Category: unitCategory(u.key),
				Reason: reasons[i], Size: u.info.Size(), ModTime: u.info.ModTime(),
			})
		}
		if u.dInfo != nil {
			items = append(items, CleanupItem{
				Path: relSlash(root, u.dAbs), Category: unitCategory(u.key),
				Reason: reasons[i], Size: u.dInfo.Size(), ModTime: u.dInfo.ModTime(),
			})
		}
	}
	return items, nil
}

func unitCategory(key string) string {
	if strings.HasPrefix(key, "curator_") {
		return CategoryCurator
	}
	return CategoryExecutions
}

// isTempPlanName은 TEMP 기획서 파일명 형식(AI_PLAN_*_TEMP.json, PLAN_*_TEMP.md)인지
// 판정한다. TEMP가 아닌 기획서·_RESULT.json은 정리 대상이 아니다.
func isTempPlanName(base string) bool {
	if strings.HasPrefix(base, "AI_PLAN_") && strings.HasSuffix(base, "_TEMP.json") {
		return true
	}
	if strings.HasPrefix(base, "PLAN_") && strings.HasSuffix(base, "_TEMP.md") {
		return true
	}
	return false
}

// scanPlans은 plans/의 고아 TEMP 기획서·raw 덤프 중 기간을 넘은 것을 대상으로
// 수집한다. 업무 폴더(심볼릭 링크 제외)는 scanWorkDir이 검사한다. 기준이 꺼져 있으면(0)
// 수집하지 않는다.
func scanPlans(root string, cfg config.RetentionConfig, now time.Time, protect *ProtectSet, tracked map[string]bool) ([]CleanupItem, error) {
	if cfg.TempPlans.MaxAgeDays <= 0 {
		return nil, nil
	}
	maxAge := time.Duration(cfg.TempPlans.MaxAgeDays) * 24 * time.Hour
	dir := filepath.Join(root, config.DataDir, "plans")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("기획서 디렉터리 조회 실패: %w", err)
	}
	var items []CleanupItem
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink == 0 && e.IsDir() {
			items = append(items, scanWorkDir(root, filepath.Join(dir, e.Name()), maxAge, now, protect, tracked)...)
			continue
		}
		if e.Type()&fs.ModeSymlink != 0 || !e.Type().IsRegular() {
			continue
		}
		base := e.Name()
		category := ""
		switch {
		case strings.HasSuffix(base, ".raw.txt"):
			category = CategoryRawDump
		case isTempPlanName(base):
			category = CategoryTempPlan
		default:
			continue // 완료 기획서·_RESULT.json 등은 대상이 아니다
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		abs := filepath.Join(dir, base)
		if protect.Has(abs) {
			continue
		}
		if tracked[relSlash(root, abs)] {
			continue
		}
		if now.Sub(info.ModTime()) > maxAge {
			items = append(items, CleanupItem{
				Path: relSlash(root, abs), Category: category,
				Reason: reasonAge, Size: info.Size(), ModTime: info.ModTime(),
			})
		}
	}
	return items, nil
}

// scanWorkDir은 plans/ 아래 업무 폴더 하나를 검사한다(심볼릭 링크 폴더는 호출 전에 걸러진다).
//   - 기간이 지난 TEMP 업무 폴더({날짜}_{해시}_TEMP)는 안의 모든 파일이 work.json·TEMP 기획서·
//     raw 덤프뿐이고(agent.TempWorkDirDisposable) 보호·git 추적 파일이 없을 때 폴더 단위 항목
//     하나로 넣는다. 나이는 폴더와 그 안 파일 중
//     가장 최근 mtime 기준이다.
//   - 그 밖의 업무 폴더(work.json이 있는 확정 폴더, 폴더 단위로 지울 수 없는 TEMP 폴더)는
//     TEMP 기획서(stage{K}_TEMP.json·PLAN_TEMP.md)와 *.raw.txt만 파일 단위로 기간 기준을 적용한다.
//     work.json·확정 단계·PLAN.md·_RESULT.json은 대상이 아니다.
//   - 중단(재개 가능) TEMP 업무 폴더(agent.ResumableTempWork)는 승인된 1단계 기획서가 남아
//     있으므로 폴더째·기획서 단위 모두 대상이 아니고 *.raw.txt만 기존 기간 기준으로 정리한다.
//     업무가 abandoned로 바뀌면 기존 규칙으로 돌아간다.
//   - TEMP도 아니고 work.json도 없는 폴더는 업무 폴더가 아니므로 건드리지 않는다.
func scanWorkDir(root, dir string, maxAge time.Duration, now time.Time, protect *ProtectSet, tracked map[string]bool) []CleanupItem {
	temp := agent.IsTempWorkDir(dir)
	if !temp {
		if info, err := os.Lstat(filepath.Join(dir, "work.json")); err != nil || !info.Mode().IsRegular() {
			return nil
		}
	}
	dirInfo, err := os.Lstat(dir)
	if err != nil || !dirInfo.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	// 중단(재개 가능) 업무 폴더는 폴더째 삭제 대상에서 제외하고(!resumable) 파일 단위
	// 정리에서도 승인 기획서를 지우지 않는다 — *.raw.txt만 대상으로 남는다.
	_, resumable := agent.ResumableTempWork(dir)

	if temp {
		// 확정 리네임 실패로 확정 파일(stage1.json·PLAN.md 등)이 든 TEMP 폴더는 폴더째 지우지 않고,
		// 중단(재개 가능) TEMP 업무도 승인 기획서가 남아 있으므로 폴더째 지우지 않는다.
		whole := !resumable && agent.TempWorkDirDisposable(dir) &&
			!protect.Has(dir) && !protect.HasUnder(dir) && !trackedUnder(tracked, relSlash(root, dir))
		newest, size := dirInfo.ModTime(), int64(0)
		for _, e := range entries {
			if !whole {
				break
			}
			if !e.Type().IsRegular() { // 하위 폴더·심볼릭 링크가 있으면 폴더째 지우지 않는다
				whole = false
				break
			}
			info, err := e.Info()
			if err != nil {
				whole = false
				break
			}
			size += info.Size()
			if info.ModTime().After(newest) {
				newest = info.ModTime()
			}
		}
		if whole && now.Sub(newest) > maxAge {
			return []CleanupItem{{
				Path: relSlash(root, dir), Category: CategoryTempPlan,
				Reason: reasonAge, Size: size, ModTime: newest, Dir: true,
			}}
		}
	}

	var items []CleanupItem
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue // 심볼릭 링크·하위 폴더는 따라가지 않는다
		}
		base := e.Name()
		category := ""
		switch {
		case strings.HasSuffix(base, ".raw.txt"):
			category = CategoryRawDump
		case agent.IsTempPlanFile(base):
			if resumable {
				continue // 중단 업무의 승인 기획서는 보존 — raw 덤프만 정리한다
			}
			category = CategoryTempPlan
		default:
			continue // work.json·확정 단계·PLAN.md·_RESULT.json
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		abs := filepath.Join(dir, base)
		if protect.Has(abs) || tracked[relSlash(root, abs)] {
			continue
		}
		if now.Sub(info.ModTime()) > maxAge {
			items = append(items, CleanupItem{
				Path: relSlash(root, abs), Category: category,
				Reason: reasonAge, Size: info.Size(), ModTime: info.ModTime(),
			})
		}
	}
	return items
}

// trackedUnder는 rel 폴더('/' 구분 루트 상대) 아래에 git 추적 파일이 있는지 반환한다.
func trackedUnder(tracked map[string]bool, rel string) bool {
	prefix := strings.TrimSuffix(rel, "/") + "/"
	for f := range tracked {
		if strings.HasPrefix(f, prefix) {
			return true
		}
	}
	return false
}

// errorLogState는 dev-flow-error.log의 회전 필요 여부와 현재 크기를 반환한다.
func errorLogState(root string, cfg config.RetentionConfig) (bool, int64) {
	path := errorLogPath(root)
	info, err := os.Stat(path)
	if err != nil {
		return false, 0
	}
	if cfg.ErrorLogMaxMB > 0 && info.Size() > mb(cfg.ErrorLogMaxMB) {
		return true, info.Size()
	}
	return false, info.Size()
}

func errorLogPath(root string) string {
	return filepath.Join(root, config.DataDir, "logs", "dev-flow-error.log")
}

// trackedFiles는 git 추적 파일 경로 집합(root 상대, '/' 구분)을 반환한다.
// git 저장소가 아니거나 조회에 실패하면 nil(검사 건너뜀)을 반환한다.
func trackedFiles(root string) map[string]bool {
	out, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		return nil
	}
	fields := strings.Split(string(out), "\x00")
	m := make(map[string]bool, len(fields))
	for _, f := range fields {
		if f == "" {
			continue
		}
		m[filepath.ToSlash(f)] = true
	}
	return m
}

// relSlash는 root 상대 경로를 '/' 구분 문자열로 반환한다.
func relSlash(root, abs string) string {
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return filepath.ToSlash(abs)
	}
	return filepath.ToSlash(rel)
}

// absRoot는 root를 절대 경로로 정규화한다(빈 값은 현재 작업 디렉터리).
func absRoot(root string) string {
	if root == "" {
		if cwd, err := os.Getwd(); err == nil {
			return cwd
		}
	}
	if abs, err := filepath.Abs(root); err == nil {
		return filepath.Clean(abs)
	}
	return root
}

// lastCleanupFile은 시작 시 자동 정리의 마지막 실행 시각을 기록하는 파일이다
// (.dev-flow/logs/.last-cleanup — 하루 1회 제한용, 런타임 산출물).
func lastCleanupFile(root string) string {
	return filepath.Join(absRoot(root), config.DataDir, "logs", ".last-cleanup")
}

// RecentlyCleaned는 24시간 안에 자동 정리를 실행했는지 반환한다. 파일이
// 없거나 파손되었으면 false(실행 허용)다.
func RecentlyCleaned(root string, now time.Time) bool {
	data, err := os.ReadFile(lastCleanupFile(root))
	if err != nil {
		return false
	}
	last, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
	if err != nil {
		return false
	}
	return now.Sub(last) < StartupInterval
}

// MarkCleanupRun은 마지막 자동 정리 시각을 원자적으로(tmp→rename) 기록한다.
func MarkCleanupRun(root string, now time.Time) error {
	path := lastCleanupFile(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(now.Format(time.RFC3339)), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
