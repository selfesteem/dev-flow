package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// Work-folder rules:
//
//	{PlansDir}/{YYYYMMDD}_{hash7}_TEMP/   (planning in progress)
//	  → on approval {YYYYMMDD}_{suffix}/  (suffix rules same as plan file names)
//
// Inside the folder live stage{K}_TEMP.json (→stage{K}.json),
// PLAN_TEMP.md (→PLAN.md), and work.json.

const workFileName = "work.json"

// WorkPlanDocName is the finalized PLAN plan name inside a work folder.
const WorkPlanDocName = "PLAN.md"

// tempWorkDirRe matches TEMP work-folder names. Group 1 is the
// requirement hash.
var tempWorkDirRe = regexp.MustCompile(`^\d{8}_([0-9a-f]{7})_TEMP$`)

// NewWorkDir creates a TEMP work folder keyed by the requirement hash. An
// existing folder is reused as-is (resubmitting the same requirement via
// [기획수정]).
func NewWorkDir(requirement string, now time.Time) (string, error) {
	sum := sha256.Sum256([]byte(requirement))
	name := fmt.Sprintf("%s_%s_TEMP", now.Format("20060102"), hex.EncodeToString(sum[:])[:7])
	dir := filepath.Join(config.PlansDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// IsTempWorkDir reports whether dir is an unfinalized TEMP work folder.
func IsTempWorkDir(dir string) bool {
	return tempWorkDirRe.MatchString(filepath.Base(dir))
}

// IsDisposableWorkFile reports whether name is a file safe to delete in a
// TEMP work folder — work.json (plus a leftover work.json.tmp while
// saving), TEMP plans (stage{K}_TEMP.json, PLAN_TEMP.md and the like), and
// *.raw.txt. Not the finalized stage files (stage{K}.json), _RESULT.json,
// or PLAN.md.
func IsDisposableWorkFile(name string) bool {
	return name == workFileName || name == workFileName+".tmp" ||
		IsTempPlanFile(name) || strings.HasSuffix(name, ".raw.txt")
}

// TempWorkDirDisposable reports whether dir may be deleted as a whole. It
// requires a TEMP work-folder name, a real directory (not a symlink), and
// every entry inside to be a regular file that IsDisposableWorkFile accepts.
// A folder whose finalizing rename (FinalizeWorkDir) failed and that holds
// finalized files (stage1.json, PLAN.md and so on) under a TEMP name yields
// false — the caller must then delete only the TEMP and raw files
// individually. Exception: the PLAN.md of a work created from an
// attachment (work.json origin attach + sourcePlanOrigin) is a copy whose
// original lives elsewhere, so it may be deleted. The PLAN.md of a PLAN
// work (origin plan) is the approved copy and stays protected. Note: an
// interrupted (resumable) work folder also yields true here; automatic
// cleanup (housekeeping) adds the agent.ResumableTempWork protection on
// top of this verdict and does not delete such folders whole — paths
// where the user explicitly discards (HITL [작업중단], session reset,
// plan revision) keep deleting the folder as before.
func TempWorkDirDisposable(dir string) bool {
	if !IsTempWorkDir(dir) {
		return false
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if !e.Type().IsRegular() {
			return false
		}
		if e.Name() == WorkPlanDocName && isAttachCopyWork(dir) {
			continue
		}
		if !IsDisposableWorkFile(e.Name()) {
			return false
		}
	}
	return true
}

// isAttachCopyWork reports whether dir's work.json is a work created from
// an attachment (its PLAN.md is a copy of an original). An unreadable
// work.json yields false (protect conservatively).
func isAttachCopyWork(dir string) bool {
	w, err := ReadWork(dir)
	return err == nil && w.Origin == "attach" && w.SourcePlanOrigin != ""
}

// ResumableTempWork reports whether dir is a TEMP work folder interrupted
// while waiting on a retry that still holds an approved stage-1 plan, and
// returns that plan's path. Conditions: ① a TEMP folder name, ② work.json
// status active, ③ stage1_TEMP.json exists and passes ValidatePlan
// (zero-byte, schema-failure, and unfinished-Architect leftovers are
// excluded). The verdict does not look at the interruptedAt field, so
// legacy folders without the field are recognized without data fixes.
func ResumableTempWork(dir string) (plan string, ok bool) {
	if !IsTempWorkDir(dir) {
		return "", false
	}
	w, err := ReadWork(dir)
	if err != nil || w.Status != workflow.WorkActive {
		return "", false
	}
	p := StagePlanPath(dir, 1)
	b, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	if err := ValidatePlan(string(b)); err != nil {
		return "", false
	}
	return p, true
}

// StagePlanPath is the path of the stage-k TEMP plan.
func StagePlanPath(dir string, k int) string {
	return filepath.Join(dir, fmt.Sprintf("stage%d_TEMP.json", k))
}

// PlanDocPathIn is the path of the PLAN-mode TEMP plan.
func PlanDocPathIn(dir string) string {
	return filepath.Join(dir, "PLAN_TEMP.md")
}

// FinalStagePath is the finalized path with _TEMP stripped from a TEMP
// plan path.
func FinalStagePath(tempPath string) string {
	base := filepath.Base(tempPath)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(strings.TrimSuffix(base, ext), "_TEMP")
	return filepath.Join(filepath.Dir(tempPath), name+ext)
}

// isPlanJSON reports whether the body is a JSON-object plan (not
// Markdown).
func isPlanJSON(content string) bool {
	var data map[string]interface{}
	return json.Unmarshal([]byte(stripMarkdownCodeBlock(strings.TrimSpace(content))), &data) == nil
}

// FinalizeWorkDir renames a TEMP work folder to {YYYYMMDD}_{suffix} and
// returns the new path. A non-TEMP folder is returned unchanged. A name
// collision appends _2, _3, and so on.
func FinalizeWorkDir(dir, planContent string, now time.Time) (string, error) {
	m := tempWorkDirRe.FindStringSubmatch(filepath.Base(dir))
	if m == nil {
		return dir, nil
	}
	var suffix string
	if isPlanJSON(planContent) {
		suffix = planSuffixWithHash(planContent, m[1])
	} else {
		suffix = planDocSuffix(planContent, m[1])
	}
	dst := filepath.Join(filepath.Dir(dir), fmt.Sprintf("%s_%s", now.Format("20060102"), suffix))
	dst = UniquePlanPath(dir, dst)
	if err := os.Rename(dir, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// ReadWork reads a work folder's work.json.
func ReadWork(dir string) (workflow.Work, error) {
	var w workflow.Work
	b, err := os.ReadFile(filepath.Join(dir, workFileName))
	if err != nil {
		return w, err
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return workflow.Work{}, fmt.Errorf("work.json 해석 실패: %w", err)
	}
	return w, nil
}

// WriteWork writes work.json atomically via a temporary file in the same
// folder followed by a rename.
func WriteWork(dir string, w workflow.Work) error {
	b, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, workFileName)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// WorkEntry is one entry of the work list.
type WorkEntry struct {
	Dir  string
	Work workflow.Work
	Mod  time.Time // work.json modification time
	// Resumable marks an interrupted (resumable) TEMP work — filled only
	// when ListWorks is given the IncludeResumableTemp option.
	Resumable bool
	// DisplayTitle is the title for display. When the work.json title is
	// empty but the plan title exists, the latter fills in (the plan file
	// is only read; work.json is never written).
	DisplayTitle string
}

// ListWorksOptions selects ListWorks behavior (no argument keeps the
// legacy behavior).
type ListWorksOptions struct {
	// IncludeResumableTemp also includes interrupted (resumable) TEMP
	// works as entries — only folders that still hold an approved
	// stage-1 plan.
	IncludeResumableTemp bool
}

// ListWorks returns the finalized work folders of plansDir, newest by
// work.json modification time. TEMP folders and folders without (or with
// a broken) work.json are excluded. With IncludeResumableTemp in opts,
// interrupted (resumable) TEMP works are included with Resumable=true, and
// when the work.json title is empty, DisplayTitle is filled from the plan
// title.
func ListWorks(plansDir string, opts ...ListWorksOptions) ([]WorkEntry, error) {
	var opt ListWorksOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	ents, err := os.ReadDir(plansDir)
	if err != nil {
		return nil, err
	}
	var out []WorkEntry
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(plansDir, e.Name())
		if IsTempWorkDir(e.Name()) {
			if !opt.IncludeResumableTemp {
				continue
			}
			p, ok := ResumableTempWork(dir)
			if !ok {
				continue
			}
			w, err := ReadWork(dir)
			if err != nil {
				continue
			}
			st, err := os.Stat(filepath.Join(dir, workFileName))
			if err != nil {
				continue
			}
			out = append(out, WorkEntry{
				Dir: dir, Work: w, Mod: st.ModTime(),
				Resumable: true, DisplayTitle: displayTitleFor(w, p),
			})
			continue
		}
		st, err := os.Stat(filepath.Join(dir, workFileName))
		if err != nil {
			continue
		}
		w, err := ReadWork(dir)
		if err != nil {
			continue
		}
		out = append(out, WorkEntry{Dir: dir, Work: w, Mod: st.ModTime()})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Mod.After(out[j].Mod) })
	return out, nil
}

// displayTitleFor is the title for displaying a work. When the work.json
// title is empty it falls back to the (approved) plan title — the
// work.json of an interrupted TEMP work is often missing its title.
func displayTitleFor(w workflow.Work, planPath string) string {
	if t := strings.TrimSpace(w.Title); t != "" {
		return t
	}
	if b, err := os.ReadFile(planPath); err == nil {
		if title, _, err := PlanPreview(string(b)); err == nil {
			return title
		}
	}
	return ""
}
