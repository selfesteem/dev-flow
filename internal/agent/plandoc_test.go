package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidatePlanDoc(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{"정상", "# 제목\n본문", false},
		{"코드펜스", "```markdown\n# 제목\n```", false},
		{"CRLF", "# 제목\r\n본문\r\n", false},
		{"빈 문자열", "", true},
		{"소제목만", "## 소제목만\n본문", true},
		{"그냥 텍스트", "그냥 텍스트", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidatePlanDoc(tt.in)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidatePlanDoc(%q) err=%v, wantErr=%v", tt.in, err, tt.wantErr)
			}
		})
	}
}

func TestNormalizePlanDocStripsFence(t *testing.T) {
	got := NormalizePlanDoc("```markdown\n# 제목\n본문\n```")
	if got != "# 제목\n본문" {
		t.Errorf("NormalizePlanDoc() = %q", got)
	}
	if got := NormalizePlanDoc("# a\r\nb\r\n"); got != "# a\nb" {
		t.Errorf("CRLF 처리 = %q", got)
	}
}

func TestPlanDocPreview(t *testing.T) {
	doc := "# 제목\n<!-- slug: x -->\n\na\nb\n\nc\nd\ne\nf\ng"
	title, head := PlanDocPreview(doc)
	if title != "제목" {
		t.Errorf("title = %q", title)
	}
	if strings.Join(head, "|") != "a|b|c|d|e" {
		t.Errorf("head = %v", head)
	}
}

func TestGeneratePlanDocFilename(t *testing.T) {
	a := GeneratePlanDocFilename("req")
	if a != GeneratePlanDocFilename("req") {
		t.Error("같은 요구사항은 같은 이름이어야 한다")
	}
	re := `PLAN_\d{8}_[0-9a-f]{7}_TEMP\.md$`
	if !IsTempPlanFile(a) || !strings.HasSuffix(a, ".md") {
		t.Errorf("형식 불일치: %s (%s)", a, re)
	}
}

func TestSummarizePlanDocFilename(t *testing.T) {
	today := time.Now().Format("20060102")
	orig := "plans/PLAN_20260101_abc1234_TEMP.md"
	tests := []struct{ name, content, want string }{
		{"slug 주석", "# 로그인\n<!-- slug: login_design -->\n본문", "PLAN_" + today + "_login_design.md"},
		{"ASCII 제목", "# Login Design\n본문", "PLAN_" + today + "_login_design.md"},
		{"한글 제목 → 해시", "# 로그인 설계\n본문", "PLAN_" + today + "_abc1234.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SummarizePlanDocFilename(orig, tt.content)
			if got != filepath.Join("plans", tt.want) {
				t.Errorf("got %q want %q", got, tt.want)
			}
		})
	}
	got := SummarizePlanDocFilename("plans/other.md", "# 한글\n")
	if filepath.Base(got) != "PLAN_"+today+"_plan.md" {
		t.Errorf("fallback = %q", got)
	}
}

func TestUniquePlanPathMarkdown(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "PLAN_20261112_x.md")
	src := filepath.Join(dir, "PLAN_20261112_abc1234_TEMP.md")
	os.WriteFile(dst, []byte("x"), 0o644)
	want := filepath.Join(dir, "PLAN_20261112_x_2.md")
	if got := UniquePlanPath(src, dst); got != want {
		t.Errorf("got %q want %q", got, want)
	}
	if got := UniquePlanPath(want, want); got != want {
		t.Errorf("src==dst: %q", got)
	}
	if got := UniquePlanPath(dst, dst); got != dst {
		t.Errorf("same: %q", got)
	}
	// src가 후보와 같으면 그대로
	os.WriteFile(want, []byte("y"), 0o644)
	if got := UniquePlanPath(want, dst); got != want {
		t.Errorf("src==cand: %q", got)
	}
}

func TestIsTempPlanFileMarkdown(t *testing.T) {
	cases := map[string]bool{
		"PLAN_20261112_abc1234_TEMP.md":      true,
		"PLAN_20261112_login.md":             false,
		"AI_PLAN_20261112_abc1234_TEMP.json": true,
		"AI_PLAN_20261112_login.json":        false,
	}
	for p, want := range cases {
		if got := IsTempPlanFile(filepath.Join("plans", p)); got != want {
			t.Errorf("IsTempPlanFile(%s) = %v", p, got)
		}
	}
}

func TestListPlanDocsNewestFirst(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	files := map[string]time.Time{
		"PLAN_20261110_old.md":          now.Add(-2 * time.Hour),
		"PLAN_20261111_new.md":          now,
		"PLAN_20261112_abc1234_TEMP.md": now.Add(time.Hour),
		"AI_PLAN_20261112_x.json":       now.Add(time.Hour),
	}
	for n, mt := range files {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("x"), 0o644)
		os.Chtimes(p, mt, mt)
	}
	got, err := ListPlanDocs(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dir, "PLAN_20261111_new.md"), filepath.Join(dir, "PLAN_20261110_old.md")}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestWriteVerificationResultSourcePlan(t *testing.T) {
	dir := t.TempDir()
	v := Verdict{Passed: true, FoundBy: VerdictFoundJSON}
	read := func(plan, src string) string {
		p, err := WriteVerificationResult(plan, "r", v, 1, "", nil, time.Now(), src, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		return string(b)
	}
	if s := read(filepath.Join(dir, "AI_PLAN_a.json"), "PLAN_x.md"); !strings.Contains(s, `"source_plan": "PLAN_x.md"`) {
		t.Errorf("source_plan 누락: %s", s)
	}
	if s := read(filepath.Join(dir, "AI_PLAN_b.json"), ""); strings.Contains(s, "source_plan") {
		t.Errorf("빈 값인데 키 존재: %s", s)
	}
}

func TestListPlanDocsIncludesWorkPlan(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	files := map[string]time.Time{
		"PLAN_20261110_flat.md":              now.Add(-2 * time.Hour),
		"20261211_work/PLAN.md":              now,
		"20261211_work/stage1.json":          now.Add(time.Hour),
		"20261211_abc1234_TEMP/PLAN_TEMP.md": now.Add(time.Hour),
		"20261211_abc1234_TEMP/PLAN.md":      now.Add(time.Hour),
		"20261211_nodoc/stage1.json":         now.Add(time.Hour),
	}
	for n, mt := range files {
		p := filepath.Join(dir, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
		os.Chtimes(p, mt, mt)
	}
	got, err := ListPlanDocs(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dir, "20261211_work", "PLAN.md"), filepath.Join(dir, "PLAN_20261110_flat.md")}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %v want %v", got, want)
	}
}
