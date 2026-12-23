package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

const (
	curatorFailureRunes = 6000
	curatorContract     = `{"candidates":[{"kind":"rule"|"build_fix","title":"","body":"","tags":[],"evidence":""}], "project_fix": {"title":"","body":""}|null}`
)

// CuratorInput은 Curator 호출 입력이자 재추출용 저장 형식이다.
type CuratorInput struct {
	Requirement, PlanTitle, PlanSummary, PlanPath, Project string
	Failures                                               []string
	Final                                                  agent.Verdict
	Stack                                                  []string
	Attempts                                               int
}

// Candidate는 Curator가 제안한 공통 지식 후보다.
type Candidate struct {
	Kind     rag.Kind
	Title    string
	Body     string
	Tags     []string
	Evidence string
}

// CuratorOutput은 Curator 출력 계약이다.
type CuratorOutput struct {
	Candidates []Candidate
	ProjectFix *struct{ Title, Body string }
}

// NeedsCurator는 Curator 호출 조건이다(재시도가 있었거나 최종 판정에 이슈가 있을 때).
func NeedsCurator(attempts int, v agent.Verdict) bool {
	return attempts > 1 || len(v.Issues) > 0 || len(v.FixRequests) > 0
}

// limitFailures는 합계 maxRunes 이내가 되도록 오래된 항목부터 버린다
// (마지막 항목이 단독으로 넘치면 뒷부분만 남긴다).
func limitFailures(fs []string, maxRunes int) []string {
	total := 0
	start := len(fs)
	for i := len(fs) - 1; i >= 0; i-- {
		n := len([]rune(fs[i]))
		if total+n > maxRunes {
			break
		}
		total += n
		start = i
	}
	out := append([]string(nil), fs[start:]...)
	if len(out) == 0 && len(fs) > 0 {
		out = []string{tailRunes(fs[len(fs)-1], maxRunes)}
	}
	return out
}

// CuratorPrompt는 Curator 프롬프트를 만든다.
func CuratorPrompt(in CuratorInput) string {
	if workflow.CurrentPromptLang() == workflow.PromptEn {
		return curatorPromptEn(in)
	}
	var b strings.Builder
	b.WriteString("당신은 개발 작업에서 재사용 가능한 교훈을 추려내는 Curator입니다. 아래 작업 기록을 읽고 지식 후보를 JSON으로만 출력하세요.\n\n")
	b.WriteString("[원 요구사항]\n" + in.Requirement + "\n\n")
	if in.PlanTitle != "" || in.PlanSummary != "" {
		b.WriteString("[기획서 요약]\n" + in.PlanTitle + "\n" + in.PlanSummary + "\n\n")
	}
	if len(in.Stack) > 0 {
		b.WriteString("[감지된 스택]\n" + strings.Join(in.Stack, ", ") + "\n\n")
	}
	fmt.Fprintf(&b, "[시도 횟수]\n%d\n\n", in.Attempts)
	if fs := limitFailures(in.Failures, curatorFailureRunes); len(fs) > 0 {
		b.WriteString("[시도별 Verifier 실패 피드백]\n")
		for i, f := range fs {
			fmt.Fprintf(&b, "--- 피드백 %d ---\n%s\n", i+1, f)
		}
		b.WriteString("\n")
	}
	b.WriteString("[최종 판정]\n")
	fmt.Fprintf(&b, "passed: %v\n", in.Final.Passed)
	for _, s := range in.Final.Issues {
		b.WriteString("- 이슈: " + s + "\n")
	}
	for _, s := range in.Final.FixRequests {
		b.WriteString("- 수정 요청: " + s + "\n")
	}
	if in.Final.Evidence != "" {
		b.WriteString("근거: " + in.Final.Evidence + "\n")
	}
	b.WriteString("\n[지시]\n")
	b.WriteString("- candidates는 다른 프로젝트에서도 통하는 일반 규칙(rule)과 빌드 수정 사례(build_fix)만 담으세요.\n")
	b.WriteString("- 프로젝트 고유 내용은 candidates에 넣지 말라. 그런 내용은 project_fix에만 쓰세요.\n")
	b.WriteString("- build_fix의 body는 \"증상 → 원인 → 해결\" 형식으로 쓰세요.\n")
	b.WriteString("- 근거가 없으면 candidates는 빈 배열로, project_fix는 null로 두세요.\n")
	b.WriteString("- 설명 없이 아래 형식의 JSON만 출력하세요.\n\n")
	b.WriteString(curatorContract + "\n")
	return b.String()
}

// curatorPromptEn은 CuratorPrompt의 영문판이다(promptLanguage: en). JSON 계약
// (curatorContract)과 kind 값(rule·build_fix)·project_fix 키는 언어와 무관하게
// 고정이다 — Curator 출력 파싱(ParseCuratorOutput)이 이 계약을 그대로 읽는다.
func curatorPromptEn(in CuratorInput) string {
	var b strings.Builder
	b.WriteString("You are the Curator, distilling reusable lessons from development work. Read the work record below and output knowledge candidates as JSON only.\n\n")
	b.WriteString("[Original requirement]\n" + in.Requirement + "\n\n")
	if in.PlanTitle != "" || in.PlanSummary != "" {
		b.WriteString("[Plan summary]\n" + in.PlanTitle + "\n" + in.PlanSummary + "\n\n")
	}
	if len(in.Stack) > 0 {
		b.WriteString("[Detected stack]\n" + strings.Join(in.Stack, ", ") + "\n\n")
	}
	fmt.Fprintf(&b, "[Attempt count]\n%d\n\n", in.Attempts)
	if fs := limitFailures(in.Failures, curatorFailureRunes); len(fs) > 0 {
		b.WriteString("[Verifier failure feedback per attempt]\n")
		for i, f := range fs {
			fmt.Fprintf(&b, "--- feedback %d ---\n%s\n", i+1, f)
		}
		b.WriteString("\n")
	}
	b.WriteString("[Final verdict]\n")
	fmt.Fprintf(&b, "passed: %v\n", in.Final.Passed)
	for _, s := range in.Final.Issues {
		b.WriteString("- issue: " + s + "\n")
	}
	for _, s := range in.Final.FixRequests {
		b.WriteString("- fix request: " + s + "\n")
	}
	if in.Final.Evidence != "" {
		b.WriteString("evidence: " + in.Final.Evidence + "\n")
	}
	b.WriteString("\n[Instructions]\n")
	b.WriteString("- candidates must contain only general rules (rule) and build fix cases (build_fix) that carry over to other projects.\n")
	b.WriteString("- Do not put project-specific content in candidates. Put such content in project_fix only.\n")
	b.WriteString("- Write build_fix bodies in \"symptom → cause → fix\" form.\n")
	b.WriteString("- If there is no evidence, leave candidates as an empty array and project_fix as null.\n")
	b.WriteString("- Output only the JSON in the format below, with no explanation.\n\n")
	b.WriteString(curatorContract + "\n")
	return b.String()
}

type rawCandidate struct {
	Kind     string   `json:"kind"`
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	Tags     []string `json:"tags"`
	Evidence string   `json:"evidence"`
}

type rawOutput struct {
	Candidates []rawCandidate `json:"candidates"`
	ProjectFix *struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"project_fix"`
}

// ParseCuratorOutput은 Curator 출력에서 JSON을 추출한다: 마지막 ``` 펜스 블록 →
// 없으면 첫 '{' ~ 마지막 '}'. 알 수 없는 kind나 빈 제목/본문 후보는 버린다.
func ParseCuratorOutput(stdout string) (CuratorOutput, error) {
	js := extractCuratorJSON(stdout)
	if js == "" {
		return CuratorOutput{}, errors.New("curator 출력에서 JSON을 찾을 수 없음")
	}
	var raw rawOutput
	if err := json.Unmarshal([]byte(js), &raw); err != nil {
		return CuratorOutput{}, fmt.Errorf("curator JSON 파싱 실패: %w", err)
	}
	var out CuratorOutput
	for _, c := range raw.Candidates {
		k := rag.Kind(strings.TrimSpace(c.Kind))
		if k != rag.KindRule && k != rag.KindBuildFix {
			continue
		}
		if strings.TrimSpace(c.Title) == "" || strings.TrimSpace(c.Body) == "" {
			continue
		}
		out.Candidates = append(out.Candidates, Candidate{Kind: k, Title: strings.TrimSpace(c.Title), Body: strings.TrimSpace(c.Body), Tags: c.Tags, Evidence: strings.TrimSpace(c.Evidence)})
	}
	if pf := raw.ProjectFix; pf != nil && strings.TrimSpace(pf.Title) != "" && strings.TrimSpace(pf.Body) != "" {
		out.ProjectFix = &struct{ Title, Body string }{strings.TrimSpace(pf.Title), strings.TrimSpace(pf.Body)}
	}
	return out, nil
}

func extractCuratorJSON(s string) string {
	// 마지막 펜스 블록: 닫는 ``` 뒤쪽부터 짝을 찾는다.
	if end := strings.LastIndex(s, "```"); end > 0 {
		if start := strings.LastIndex(s[:end], "```"); start >= 0 {
			block := s[start+3 : end]
			block = strings.TrimPrefix(strings.TrimSpace(block), "json")
			if i, j := strings.Index(block, "{"), strings.LastIndex(block, "}"); i >= 0 && j > i {
				return block[i : j+1]
			}
		}
	}
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		return s[i : j+1]
	}
	return ""
}

// ApplyCuratorOutput은 후보를 공통 저장소에 pending 으로, project_fix 를 프로젝트 저장소에
// approved failure_fix 로 적재한다. 재제안 차단(rejected)은 Store.Add 가 처리한다.
// added/merged/suppressed 는 공통 후보 기준 집계다. projectFix 는 적재된 프로젝트 항목(없으면 nil)으로,
// 호출부가 임베딩한다.
func ApplyCuratorOutput(global, project *rag.Store, out CuratorOutput, src rag.Source) (added, merged, suppressed int, projectFix *rag.Entry, err error) {
	if global != nil {
		for _, c := range out.Candidates {
			body := c.Body
			if c.Evidence != "" {
				body += "\n근거: " + c.Evidence
			}
			_, outcome, aerr := global.Add(rag.Entry{Kind: c.Kind, Status: rag.StatusPending, Title: c.Title, Body: body,
				SearchText: joinText(c.Title, c.Body, c.Evidence), Tags: c.Tags, Sources: []rag.Source{src}})
			if aerr != nil {
				return added, merged, suppressed, nil, aerr
			}
			switch outcome {
			case rag.AddCreated:
				added++
			case rag.AddMerged:
				merged++
			case rag.AddSuppressed:
				suppressed++
			}
		}
	}
	if project != nil && out.ProjectFix != nil {
		pf := out.ProjectFix
		e, _, aerr := project.Add(rag.Entry{Kind: rag.KindFailureFix, Status: rag.StatusApproved, Title: pf.Title, Body: pf.Body,
			SearchText: joinText(pf.Title, pf.Body), Fingerprint: projectFingerprint(rag.KindFailureFix, pf.Title, src.Plan),
			Sources: []rag.Source{src}})
		if aerr != nil {
			return added, merged, suppressed, nil, aerr
		}
		projectFix = &e
	}
	return added, merged, suppressed, projectFix, nil
}

// IngestFallbackFailureFix는 Curator 없이 만든 failure_fix 를 프로젝트 저장소에 적재한다.
// Failures 가 비었거나 시도가 1회면 아무것도 하지 않는다(빈 본문 항목 방지).
func IngestFallbackFailureFix(project *rag.Store, in CuratorInput, execLog string, at time.Time) (*rag.Entry, error) {
	if project == nil || in.Attempts <= 1 || len(in.Failures) == 0 {
		return nil, nil
	}
	content, _ := os.ReadFile(in.PlanPath)
	title, body := FallbackFailureFix(CompletedTask{PlanContent: string(content), Requirement: in.Requirement, Failures: in.Failures, Attempts: in.Attempts})
	plan := filepath.Base(in.PlanPath)
	info := parsePlan(string(content), in.Requirement)
	e, _, err := project.Add(rag.Entry{Kind: rag.KindFailureFix, Status: rag.StatusApproved, Title: title, Body: body,
		SearchText: failureSearchText(info, in.Requirement, in.Failures), Fingerprint: projectFingerprint(rag.KindFailureFix, title, plan),
		Sources: source(in.Project, plan, execLog, at)})
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// CuratorInputName은 Curator 입력 파일 이름이다 — {기획서 키(.json 제외)}.input.json.
// 업무 폴더 기획서는 키의 '/'를 "__"로 바꿔 업무마다 겹치는 stage1.json이 서로 덮어쓰지 않게 하고,
// 평면 기획서는 기존 이름({base}.input.json)과 같다.
func CuratorInputName(planPath string) string {
	key := strings.TrimSuffix(PlanKey(config.PlansDir, planPath), ".json")
	return strings.ReplaceAll(key, "/", "__") + ".input.json"
}

// SaveCuratorInput은 dir/CuratorInputName(기획서) 으로 입력을 저장하고 경로를 돌려준다.
func SaveCuratorInput(dir string, in CuratorInput) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, CuratorInputName(in.PlanPath))
	data, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	return path, os.Rename(tmp, path)
}

// LoadCuratorInput은 SaveCuratorInput 이 만든 파일을 읽는다.
func LoadCuratorInput(path string) (CuratorInput, error) {
	var in CuratorInput
	data, err := os.ReadFile(path)
	if err != nil {
		return in, err
	}
	return in, json.Unmarshal(data, &in)
}

// SaveCuratorLog는 Curator 실행 원문(stdout·stderr·에러)을 dir/curator_{시각}.log 로 남기고 경로를 돌려준다.
// 저장에 실패하면 빈 문자열을 돌려준다.
func SaveCuratorLog(dir string, res agent.CaptureResult, runErr error) string {
	path := filepath.Join(dir, "curator_"+time.Now().Format("20060102_150405")+".log")
	body := res.Stdout
	if res.Stderr != "" {
		body += "\n--- stderr ---\n" + res.Stderr
	}
	if runErr != nil {
		body += "\n--- error ---\n" + runErr.Error()
	}
	if os.MkdirAll(dir, 0o755) == nil && os.WriteFile(path, []byte(body), 0o644) == nil {
		return path
	}
	return ""
}
