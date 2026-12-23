package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

const (
	titleFallbackRunes = 60
	failureTailRunes   = 800
)

// CompletedTask는 검증을 통과한 작업의 적재 입력이다.
// PlansDir는 기획서 키(PlanKey)의 기준 디렉터리다(빈 값이면 config.PlansDir).
// WorkTitle·StageIndex·StageTitle은 여러 단계 업무의 단계 정보(WorkStageLabel)다 — 있으면 적재 제목이
// "{업무 제목} — K단계: {단계 제목}"이 되고, 비어 있으면(평면·1단계 업무) 기획서 제목 그대로다.
type CompletedTask struct {
	PlanPath, PlanContent, Requirement, ResultPath, ExecLog string
	PlansDir                                                string
	WorkTitle, StageTitle                                   string
	StageIndex                                              int
	Attempts                                                int
	Verdict                                                 agent.Verdict
	Failures                                                []string
	At                                                      time.Time
}

// planInfo는 기획서에서 뽑은 제목·요약·작업 제목들이다.
type planInfo struct {
	Title, Summary string
	Tasks          []string
}

func parsePlan(content, requirement string) planInfo {
	var info planInfo
	title, summary, err := agent.PlanPreview(content)
	if err == nil {
		info.Title, info.Summary = strings.TrimSpace(title), strings.TrimSpace(summary)
		info.Tasks = planTaskTitles(content)
	}
	if info.Title == "" {
		info.Title = truncateRunes(strings.Join(strings.Fields(requirement), " "), titleFallbackRunes)
	}
	return info
}

// taskInfo는 작업의 기획서 정보다 — 업무 단계 정보가 있으면 제목을 단계 제목으로 바꾼다.
func taskInfo(t CompletedTask) planInfo {
	info := parsePlan(t.PlanContent, t.Requirement)
	info.Title = workStageTitle(t.WorkTitle, t.StageIndex, t.StageTitle, info.Title)
	return info
}

// workStageTitle은 업무 단계 적재 제목 "{업무 제목} — K단계: {단계 제목}"이다.
// 적재 제목은 중복 판별 키로도 쓰이므로 저장된 기존 항목과 키가 일치해야 한다 —
// 그래서 프롬프트 언어와 무관하게 ko 형식을 고정하는 workflow.StageRequirementKo를
// 쓰고 workflow.StageRequirement(프롬프트 언어를 따름)를 쓰지 않는다. 업무 제목이나
// 단계 번호가 없으면 planTitle 그대로, 단계 제목이 비면 planTitle을 쓴다.
func workStageTitle(workTitle string, k int, stageTitle, planTitle string) string {
	if strings.TrimSpace(workTitle) == "" || k <= 0 {
		return planTitle
	}
	if strings.TrimSpace(stageTitle) == "" {
		stageTitle = planTitle
	}
	return workflow.StageRequirementKo(workflow.Work{Title: workTitle}, workflow.WorkStage{Index: k, Title: stageTitle})
}

// WorkStageLabel은 업무 w의 k단계 적재 제목 재료(업무 제목·단계 제목)다. 단계가 2개 이상이고
// k단계가 있을 때만 값을 주고, 그 밖(1단계 업무·단계 없음)은 빈 값이라 기획서 제목이 유지된다.
func WorkStageLabel(w workflow.Work, k int) (workTitle, stageTitle string) {
	if len(w.Stages) < 2 {
		return "", ""
	}
	for _, s := range w.Stages {
		if s.Index == k {
			return w.Title, s.Title
		}
	}
	return "", ""
}

// planTaskTitles는 tasks / implementation_steps 의 각 항목 제목(문자열 또는 title/name/description)을 모은다.
func planTaskTitles(content string) []string {
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "```") {
		trimmed = strings.TrimPrefix(trimmed, "```json")
		trimmed = strings.TrimPrefix(trimmed, "```")
		trimmed = strings.TrimSuffix(strings.TrimSpace(trimmed), "```")
	}
	var plan map[string]interface{}
	if json.Unmarshal([]byte(trimmed), &plan) != nil {
		return nil
	}
	var out []string
	for _, key := range []string{"tasks", "implementation_steps"} {
		arr, _ := plan[key].([]interface{})
		for _, it := range arr {
			switch v := it.(type) {
			case string:
				out = append(out, v)
			case map[string]interface{}:
				for _, f := range []string{"title", "name", "description"} {
					if s, ok := v[f].(string); ok && strings.TrimSpace(s) != "" {
						out = append(out, s)
						break
					}
				}
			}
		}
	}
	return out
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func tailRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[len(r)-n:])
	}
	return s
}

func planBody(info planInfo, requirement string) string {
	var b strings.Builder
	if requirement != "" {
		b.WriteString("요구사항: " + requirement + "\n")
	}
	if info.Summary != "" {
		b.WriteString("요약: " + info.Summary + "\n")
	}
	if len(info.Tasks) > 0 {
		b.WriteString("작업:\n")
		for i, t := range info.Tasks {
			fmt.Fprintf(&b, "  %d. %s\n", i+1, t)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func resultBody(info planInfo, attempts int, issues []string, evidence string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s — 시도 %d회 만에 검증 통과", info.Title, attempts)
	if len(issues) > 0 {
		b.WriteString("\n재시도 중 발견된 이슈:\n")
		for i, s := range issues {
			fmt.Fprintf(&b, "  %d. %s\n", i+1, s)
		}
	} else {
		b.WriteString("\n이슈 없음")
	}
	if evidence != "" {
		b.WriteString("\n근거: " + evidence)
	}
	return strings.TrimRight(b.String(), "\n")
}

// joinText는 비지 않은 조각을 줄바꿈으로 잇는다(검색 텍스트용 — 라벨 없음).
func joinText(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n")
}

// planSearchText는 plan 항목의 검색 텍스트다: 제목·요구사항·요약·작업 제목(라벨 없이).
func planSearchText(info planInfo, requirement string) string {
	return joinText(append([]string{info.Title, requirement, info.Summary}, info.Tasks...)...)
}

// resultSearchText는 result 항목의 검색 텍스트다: 제목·요구사항·재시도 이슈(상투 문구 없이).
func resultSearchText(info planInfo, requirement string, issues []string) string {
	return joinText(append([]string{info.Title, requirement}, issues...)...)
}

// feedbackLabels는 Verifier 피드백 본문(Verdict.FeedbackBody)의 라벨이다 — 검색 텍스트에서 뺀다.
var feedbackLabels = []string{"발견된 이슈:", "수정 요청:", "근거:", "(구조화된 이슈 항목이 없음 — 실행 로그 참조)"}

// StripFeedbackLabels는 피드백 문자열에서 라벨과 "  1." 같은 번호를 지워 내용만 남긴다.
func StripFeedbackLabels(s string) string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		for _, l := range feedbackLabels {
			line = strings.TrimSpace(strings.TrimPrefix(line, l))
		}
		if i := strings.Index(line, ". "); i > 0 && i <= 3 && strings.Trim(line[:i], "0123456789") == "" {
			line = strings.TrimSpace(line[i+2:])
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// failureSearchText는 failure_fix 항목의 검색 텍스트다: 제목·요구사항·마지막 실패 내용(라벨 제거).
func failureSearchText(info planInfo, requirement string, failures []string) string {
	last := ""
	if n := len(failures); n > 0 {
		last = tailRunes(StripFeedbackLabels(failures[n-1]), failureTailRunes)
	}
	return joinText(info.Title, requirement, last)
}

// PlanKey는 지식 출처·중복 판별에 쓰는 기획서 키다 — plansDir 기준 상대경로('/' 구분).
// 업무 폴더 파일은 "{폴더}/stage1.json"처럼 폴더를 포함해 업무마다 겹치는 파일명을 구분하고,
// 평면 파일은 상대경로가 곧 파일명이라 기존에 저장된 키(basename)와 같다.
// 한쪽만 절대 경로면 둘 다 절대 경로로 바꿔 비교하며, plansDir 밖이거나 계산에 실패하면 basename이다.
func PlanKey(plansDir, path string) string {
	base, target := filepath.Clean(plansDir), filepath.Clean(path)
	if filepath.IsAbs(base) != filepath.IsAbs(target) {
		ab, err1 := filepath.Abs(base)
		at, err2 := filepath.Abs(target)
		if err1 != nil || err2 != nil {
			return filepath.Base(path)
		}
		base, target = ab, at
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.Base(path)
	}
	return filepath.ToSlash(rel)
}

// plansDirOr는 비어 있으면 기본 기획서 디렉터리를 돌려준다.
func plansDirOr(dir string) string {
	if dir == "" {
		return config.PlansDir
	}
	return dir
}

// projectFingerprint는 프로젝트 저장소 항목(plan/result/failure_fix)의 중복 판별 키다.
// 최종 기획서 키(PlanKey)를 포함해 제목이 같은 다른 작업이 병합되지 않게 한다(M7).
func projectFingerprint(kind rag.Kind, title, plan string) string {
	return rag.Fingerprint(kind, title+"\n@"+plan)
}

// FallbackFailureFix는 Curator 없이 만드는 failure_fix 항목의 제목·본문이다.
func FallbackFailureFix(t CompletedTask) (title, body string) {
	info := taskInfo(t)
	title = "수정 이력: " + info.Title
	last := ""
	if n := len(t.Failures); n > 0 {
		last = tailRunes(t.Failures[n-1], failureTailRunes)
	}
	return title, fmt.Sprintf("%s → 재시도 %d회 후 통과", last, t.Attempts-1)
}

func source(project, plan, execLog string, at time.Time) []rag.Source {
	return []rag.Source{{Project: project, Plan: plan, ExecLog: execLog, At: at}}
}

func absProject() string {
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return ""
}

// IngestCompleted는 완료된 작업을 프로젝트 저장소에 plan·result(+failure_fix) 항목으로
// 승인 상태로 적재한다. 같은 항목은 Store.Add 가 병합한다. 반환은 저장(또는 병합)된 항목들이다.
// 임베딩은 호출부가 EmbedEntries 로 따로 수행한다.
func IngestCompleted(project *rag.Store, t CompletedTask, withFailureFix bool) ([]rag.Entry, error) {
	if project == nil {
		return nil, nil
	}
	info := taskInfo(t)
	plan := PlanKey(plansDirOr(t.PlansDir), t.PlanPath)
	src := source(absProject(), plan, t.ExecLog, t.At)
	specs := []rag.Entry{
		{Kind: rag.KindPlan, Title: info.Title, Body: planBody(info, t.Requirement), SearchText: planSearchText(info, t.Requirement)},
		{Kind: rag.KindResult, Title: "결과: " + info.Title, Body: resultBody(info, t.Attempts, t.Verdict.Issues, t.Verdict.Evidence),
			SearchText: resultSearchText(info, t.Requirement, t.Verdict.Issues)},
	}
	if withFailureFix {
		title, body := FallbackFailureFix(t)
		specs = append(specs, rag.Entry{Kind: rag.KindFailureFix, Title: title, Body: body, SearchText: failureSearchText(info, t.Requirement, t.Failures)})
	}
	var out []rag.Entry
	for _, e := range specs {
		e.Status, e.Sources = rag.StatusApproved, src
		e.Fingerprint = projectFingerprint(e.Kind, e.Title, plan)
		stored, _, err := project.Add(e)
		if err != nil {
			return out, err
		}
		out = append(out, stored)
	}
	return out, nil
}

// PlanDocTask는 PLAN 모드로 확정된 마크다운 기획서의 적재 입력이다.
// PlansDir는 기획서 키(PlanKey)의 기준 디렉터리다(빈 값이면 config.PlansDir).
type PlanDocTask struct {
	PlanPath, Content, Requirement, PlansDir string
	At                                       time.Time
}

const planDocSummaryRunes = 300

// parsePlanDoc은 마크다운 기획서에서 제목·요약(미리보기 head 앞 300자)·`## ` 소제목 목록을 뽑는다.
func parsePlanDoc(content, requirement string) planInfo {
	title, head := agent.PlanDocPreview(content)
	info := planInfo{
		Title:   strings.TrimSpace(title),
		Summary: truncateRunes(strings.Join(strings.Fields(strings.Join(head, " ")), " "), planDocSummaryRunes),
	}
	for _, line := range strings.Split(agent.NormalizePlanDoc(content), "\n") {
		if strings.HasPrefix(line, "## ") {
			if h := strings.TrimSpace(line[3:]); h != "" {
				info.Tasks = append(info.Tasks, h)
			}
		}
	}
	if info.Title == "" {
		info.Title = truncateRunes(strings.Join(strings.Fields(requirement), " "), titleFallbackRunes)
	}
	return info
}

// planDocEntry는 마크다운 기획서의 plan 항목(저장 전)을 만든다.
func planDocEntry(content, requirement, key string, at time.Time) rag.Entry {
	info := parsePlanDoc(content, requirement)
	return rag.Entry{
		Kind: rag.KindPlan, Title: info.Title, Body: planBody(info, requirement), SearchText: planSearchText(info, requirement),
		Status: rag.StatusApproved, Sources: source(absProject(), key, "", at),
		Fingerprint: projectFingerprint(rag.KindPlan, info.Title, key),
	}
}

// IngestPlanDoc은 확정된 마크다운 기획서를 프로젝트 저장소에 plan 항목 1건으로 적재한다.
func IngestPlanDoc(project *rag.Store, t PlanDocTask) ([]rag.Entry, error) {
	if project == nil {
		return nil, nil
	}
	stored, _, err := project.Add(planDocEntry(t.Content, t.Requirement, PlanKey(plansDirOr(t.PlansDir), t.PlanPath), t.At))
	if err != nil {
		return nil, err
	}
	return []rag.Entry{stored}, nil
}

// PlanEntryIDs는 출처 기획서 키(PlanKey)가 planKey 인 plan·result 항목의 ID들이다
// (첨부한 기획서를 지식 검색에서 제외할 때 쓴다).
func PlanEntryIDs(project *rag.Store, planKey string) ([]string, error) {
	if project == nil {
		return nil, nil
	}
	es, err := project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindPlan, rag.KindResult}})
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range es {
		for _, src := range e.Sources {
			if src.Plan == planKey {
				ids = append(ids, e.ID)
				break
			}
		}
	}
	return ids, nil
}

// EmbedEntries는 각 항목을 항목당 timeout 안에서 임베딩해 저장한다.
// 실패한 항목은 건너뛰고 첫 에러를 돌려준다(저장 자체는 막지 않는다). timeout<=0 이면 3초.
func EmbedEntries(store *rag.Store, entries []rag.Entry, emb rag.Embedder, timeout time.Duration) error {
	if store == nil || emb == nil {
		return nil
	}
	if timeout <= 0 {
		timeout = defaultEmbedTimeout
	}
	var first error
	for _, e := range entries {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		err := store.EmbedEntry(ctx, e, emb)
		cancel()
		if err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Backfill은 plansDir 의 완료 기획서를 프로젝트 저장소에 적재한다 — 평면 AI_PLAN_*.json과
// 업무 폴더의 */stage*.json(TEMP·_RESULT 제외), 평면 PLAN_*.md와 업무 폴더의 */PLAN.md(TEMP 제외).
// TEMP 업무 폴더는 건너뛴다. 같은 이름의 _RESULT.json 이 있으면 result 항목도 만든다.
// 키는 PlanKey(plansDir 기준 상대경로)라 업무마다 겹치는 stage1.json도 따로 적재된다.
// added 는 새로 생성된 항목 수, skipped 는 병합·억제된 항목 수다.
func Backfill(project *rag.Store, plansDir string) (added, skipped int, err error) {
	plans, err := backfillGlob(plansDir, "AI_PLAN_*.json", "*/stage*.json")
	if err != nil {
		return 0, 0, err
	}
	proj := absProject()
	count := func(outcome rag.AddOutcome) {
		if outcome == rag.AddCreated {
			added++
		} else {
			skipped++
		}
	}
	for _, p := range plans {
		base := filepath.Base(p)
		if strings.HasSuffix(base, "_RESULT.json") || agent.IsTempPlanFile(p) {
			continue
		}
		key := PlanKey(plansDir, p)
		content, rerr := os.ReadFile(p)
		if rerr != nil {
			return added, skipped, rerr
		}
		var res *agent.VerificationResult
		if rb, rerr := os.ReadFile(agent.ResultFilename(p)); rerr == nil {
			var r agent.VerificationResult
			if json.Unmarshal(rb, &r) == nil {
				res = &r
			}
		}
		requirement := ""
		if res != nil {
			requirement = res.Requirement
		}
		info := parsePlan(string(content), requirement)
		info.Title = backfillStageTitle(p, info.Title)
		at := time.Time{}
		if fi, serr := os.Stat(p); serr == nil {
			at = fi.ModTime()
		}
		execLog := ""
		if res != nil {
			execLog = res.ExecutionLog
			if t, perr := time.Parse(time.RFC3339, res.VerifiedAt); perr == nil {
				at = t
			}
		}
		src := source(proj, key, execLog, at)
		specs := []rag.Entry{{Kind: rag.KindPlan, Title: info.Title, Body: planBody(info, requirement), SearchText: planSearchText(info, requirement)}}
		if res != nil {
			specs = append(specs, rag.Entry{Kind: rag.KindResult, Title: "결과: " + info.Title, Body: resultBody(info, res.Attempts, res.Issues, res.Evidence),
				SearchText: resultSearchText(info, requirement, res.Issues)})
		}
		for _, e := range specs {
			e.Status, e.Sources = rag.StatusApproved, src
			e.Fingerprint = projectFingerprint(e.Kind, e.Title, key)
			_, outcome, aerr := project.Add(e)
			if aerr != nil {
				return added, skipped, aerr
			}
			count(outcome)
		}
	}
	docs, err := backfillGlob(plansDir, "PLAN_*.md", "*/PLAN.md")
	if err != nil {
		return added, skipped, err
	}
	for _, p := range docs {
		if agent.IsTempPlanFile(p) {
			continue
		}
		content, rerr := os.ReadFile(p)
		if rerr != nil {
			return added, skipped, rerr
		}
		at := time.Time{}
		if fi, serr := os.Stat(p); serr == nil {
			at = fi.ModTime()
		}
		_, outcome, aerr := project.Add(planDocEntry(string(content), "", PlanKey(plansDir, p), at))
		if aerr != nil {
			return added, skipped, aerr
		}
		count(outcome)
	}
	return added, skipped, nil
}

// stageFileRe는 업무 폴더의 확정 단계 기획서 이름이다. 그룹 1이 단계 번호다.
var stageFileRe = regexp.MustCompile(`^stage(\d+)\.json$`)

// backfillStageTitle은 업무 폴더의 stage{K}.json이면 같은 폴더 work.json으로 단계 적재 제목을 만든다.
// 평면 기획서·work.json을 읽지 못함·단계가 없음·1단계 업무면 planTitle 그대로다.
func backfillStageTitle(path, planTitle string) string {
	m := stageFileRe.FindStringSubmatch(filepath.Base(path))
	if m == nil {
		return planTitle
	}
	k, err := strconv.Atoi(m[1])
	if err != nil {
		return planTitle
	}
	w, err := agent.ReadWork(filepath.Dir(path))
	if err != nil {
		return planTitle
	}
	workTitle, stageTitle := WorkStageLabel(w, k)
	return workStageTitle(workTitle, k, stageTitle, planTitle)
}

// backfillGlob은 plansDir 의 평면 패턴(flat)과 업무 폴더 패턴(inWork, "*/…") 결과를 정렬해 합친다.
// TEMP 업무 폴더 안의 파일은 제외한다(아직 확정되지 않은 업무).
func backfillGlob(plansDir, flat, inWork string) ([]string, error) {
	out, err := filepath.Glob(filepath.Join(plansDir, flat))
	if err != nil {
		return nil, err
	}
	sort.Strings(out)
	work, err := filepath.Glob(filepath.Join(plansDir, inWork))
	if err != nil {
		return nil, err
	}
	sort.Strings(work)
	for _, p := range work {
		if !agent.IsTempWorkDir(filepath.Dir(p)) {
			out = append(out, p)
		}
	}
	return out, nil
}

// SuspectTargets는 Builder·Verifier 에 주입된 공통(global) 항목 중 아직 이번 작업에서
// suspect 로 표시하지 않은 ID 를 돌려준다(작업당 항목별 1회).
func SuspectTargets(k workflow.KnowledgeState) []string {
	seen := map[string]bool{}
	for _, id := range k.SuspectMarked {
		seen[id] = true
	}
	var out []string
	for _, stage := range []string{"builder", "verifier"} {
		for _, r := range k.ForStage(stage) {
			if r.Scope != scopeGlobal || seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			out = append(out, r.ID)
		}
	}
	return out
}
