package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/usage"
)

// Final plan file-name rules:
//
//	AI_PLAN_{YYYYMMDD}_{suffix}.json
//
// The suffix is picked in this order (all [a-z0-9_], at most maxSlugLen
// chars, cut at word boundaries):
//  1. the plan JSON's slug field (the Architect prompt requires an
//     English slug)
//  2. title, when purely ASCII — a title mixed with Korean leaves only
//     meaningless fragments after non-ASCII removal ("DB_DB_+"), so it is
//     not used
//  3. the 7-char requirement hash from the TEMP file name
//     (AI_PLAN_{date}_{hash}_TEMP.json)
//  4. "plan" when nothing else works
const maxSlugLen = 40

var (
	slugInvalid = regexp.MustCompile(`[^a-z0-9]+`)
	tempHashRe  = regexp.MustCompile(`^AI_PLAN_\d{8}_([0-9a-f]{7})_TEMP\.json$`)
	// TEMP file name of a PLAN-mode Markdown plan
	tempStageRe   = regexp.MustCompile(`^stage\d+_TEMP\.json$`)
	tempDocHashRe = regexp.MustCompile(`^PLAN_\d{8}_([0-9a-f]{7})_TEMP\.md$`)
)

// normalizeSlug normalizes an arbitrary string into an [a-z0-9_] slug.
// Non-ASCII is removed.
func normalizeSlug(s string) string {
	s = slugInvalid.ReplaceAllString(strings.ToLower(s), "_")
	s = strings.Trim(s, "_")
	if len(s) > maxSlugLen {
		cut := s[:maxSlugLen]
		// When the next character is a separator, the word ended intact.
		if s[maxSlugLen] != '_' {
			if i := strings.LastIndex(cut, "_"); i > 0 {
				cut = cut[:i]
			}
		}
		s = strings.Trim(cut, "_")
	}
	return s
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

// planFields extracts title·slug from a plan body (code fences allowed).
func planFields(content string) (title, slug string) {
	trimmed := stripMarkdownCodeBlock(strings.TrimSpace(content))
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(trimmed), &data); err == nil {
		title, _ = data["title"].(string)
		slug, _ = data["slug"].(string)
		return title, slug
	}
	return extractPlanTitle(content), ""
}

// PlanTitle extracts the title from a plan body and normalizes it for the
// commit message (outer whitespace trimmed, newlines to spaces — P1-1).
// An absent title yields an empty string.
func PlanTitle(content string) string {
	title, _ := planFields(content)
	return strings.TrimSpace(strings.ReplaceAll(title, "\n", " "))
}

// planSuffix picks the name appended after the date per the rules above.
func planSuffix(originalPath, content string) string {
	hash := ""
	if m := tempHashRe.FindStringSubmatch(filepath.Base(originalPath)); m != nil {
		hash = m[1]
	}
	return planSuffixWithHash(content, hash)
}

// planSuffixWithHash is the body of planSuffix and takes the TEMP hash
// directly (for work folders).
func planSuffixWithHash(content, hash string) string {
	title, slug := planFields(content)
	if s := normalizeSlug(slug); s != "" {
		return s
	}
	if isASCII(title) {
		if s := normalizeSlug(title); s != "" {
			return s
		}
	}
	if hash != "" {
		return hash
	}
	return "plan"
}

// SummarizePlanFilename computes the plan's final path after verification
// passes (pure function). Collisions with a different plan of the same
// name are resolved by UniquePlanPath.
func SummarizePlanFilename(originalPath string, planContent string) string {
	date := time.Now().Format("20060102")
	return filepath.Join(filepath.Dir(originalPath), fmt.Sprintf("AI_PLAN_%s_%s.json", date, planSuffix(originalPath, planContent)))
}

// UniquePlanPath appends _2, _3, and so on to dst when a file other than
// src already exists there, and returns a free path. os.Rename silently
// overwrites its target, so this keeps a same-slug plan on the same day
// from erasing an earlier one.
func UniquePlanPath(src, dst string) string {
	if dst == src {
		return dst
	}
	if _, err := os.Stat(dst); os.IsNotExist(err) {
		return dst
	}
	ext := filepath.Ext(dst)
	base := strings.TrimSuffix(dst, ext)
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s_%d%s", base, i, ext)
		if cand == src {
			return cand
		}
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
}

// --- Verifier result files ---

// VerificationResult is the verdict record saved next to the plan when
// verification passes.
type VerificationResult struct {
	Plan         string   `json:"plan"`
	Requirement  string   `json:"requirement,omitempty"`
	Passed       bool     `json:"passed"`
	FoundBy      string   `json:"found_by"`
	Issues       []string `json:"issues"`
	FixRequests  []string `json:"fix_requests"`
	Evidence     string   `json:"evidence"`
	Attempts     int      `json:"attempts"`
	VerifiedAt   string   `json:"verified_at"`
	ExecutionLog string   `json:"execution_log,omitempty"`
	// OutputTail is the Verifier output tail kept only when there is no
	// JSON verdict (string fallback).
	OutputTail []string `json:"output_tail,omitempty"`
	// SourcePlan is the path of the PLAN-mode Markdown plan that BUILD
	// used as input (relative to the working directory, e.g.
	// .dev-flow/plans/PLAN_….md).
	SourcePlan string `json:"source_plan,omitempty"`
	// VerifiedBy is the agent that produced the verdict (tracks which
	// model judged it after fallback switching, design 23 §6).
	VerifiedBy *AgentRef `json:"verified_by,omitempty"`
	// Work·Stage are filled only for a stage result inside a work folder
	// (work folder name, "K/N").
	Work  string `json:"work,omitempty"`
	Stage string `json:"stage,omitempty"`
	// Usage is the per-role token usage of this work unit (aggregated from
	// each CLI's local records over the execution time window).
	Usage *usage.Report `json:"usage,omitempty"`
}

// ResultWork is the work attribution recorded in a result file.
type ResultWork struct {
	Dir          string // work folder path (only the basename is recorded)
	Stage, Total int
}

// AgentRef is the agent identification recorded in a result file. Result
// files are auto-committed and pushed, so the raw args (which may contain
// API keys·tokens) are not kept — only the model value.
type AgentRef struct {
	Name  string `json:"name"`
	Cmd   string `json:"cmd"`
	Model string `json:"model,omitempty"`
}

const resultTailLines = 30

// ResultFilename is the result-file path paired with a plan path.
func ResultFilename(planPath string) string {
	return strings.TrimSuffix(planPath, ".json") + "_RESULT.json"
}

// WriteVerificationResult stores the verdict atomically as
// {plan}_RESULT.json and returns the path.
func WriteVerificationResult(planPath, requirement string, v Verdict, attempts int, execLog string, output []string, at time.Time, sourcePlan string, verifiedBy *AgentRef, work *ResultWork, usageReport *usage.Report) (string, error) {
	r := VerificationResult{
		Plan:         filepath.Base(planPath),
		Requirement:  requirement,
		Passed:       v.Passed,
		FoundBy:      v.FoundBy,
		Issues:       v.Issues,
		FixRequests:  v.FixRequests,
		Evidence:     v.Evidence,
		Attempts:     attempts,
		VerifiedAt:   at.Format(time.RFC3339),
		ExecutionLog: execLog,
		SourcePlan:   sourcePlan,
		VerifiedBy:   verifiedBy,
		Usage:        usageReport,
	}
	if work != nil {
		r.Work = filepath.Base(work.Dir)
		r.Stage = fmt.Sprintf("%d/%d", work.Stage, work.Total)
	}
	if r.Issues == nil {
		r.Issues = []string{}
	}
	if r.FixRequests == nil {
		r.FixRequests = []string{}
	}
	if v.FoundBy != VerdictFoundJSON {
		tail := output
		if len(tail) > resultTailLines {
			tail = tail[len(tail)-resultTailLines:]
		}
		r.OutputTail = tail
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	path := ResultFilename(planPath)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}

// IsTempPlanFile reports whether a path is an unfinalized TEMP plan
// (AI_PLAN_{date}_{hash}_TEMP.json, including stage{K}_TEMP.json and
// PLAN_TEMP.md inside work folders). A safety guard that restricts
// cleanup (deletion) targets to the TEMP forms.
func IsTempPlanFile(path string) bool {
	base := filepath.Base(path)
	return tempHashRe.MatchString(base) || tempDocHashRe.MatchString(base) || tempStageRe.MatchString(base) || base == "PLAN_TEMP.md"
}
