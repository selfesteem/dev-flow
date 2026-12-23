package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// chdirTemp는 상대 경로(config.PlansDir)를 쓰는 함수를 위해 임시 작업 디렉터리로 이동한다.
func chdirTemp(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
}

func TestNewWorkDirTempName(t *testing.T) {
	chdirTemp(t)
	now := time.Now()
	dir, err := NewWorkDir("요구사항", now)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d{8}_[0-9a-f]{7}_TEMP$`).MatchString(filepath.Base(dir)) {
		t.Fatalf("basename=%q", filepath.Base(dir))
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatalf("디렉터리 없음: %v", err)
	}
	if !IsTempWorkDir(dir) {
		t.Fatal("IsTempWorkDir=false")
	}
	dir2, err := NewWorkDir("요구사항", now)
	if err != nil || dir2 != dir {
		t.Fatalf("재호출 dir2=%q err=%v", dir2, err)
	}
}

func writeStage1(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(StagePlanPath(dir, 1), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFinalizeWorkDirSlug(t *testing.T) {
	chdirTemp(t)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.Local)
	dir, _ := NewWorkDir("r", now)
	content := `{"title":"x","slug":"retention_cleanup"}`
	writeStage1(t, dir, content)
	got, err := FinalizeWorkDir(dir, content, now)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "20261211_retention_cleanup" {
		t.Fatalf("got=%q", got)
	}
	if _, err := os.Stat(StagePlanPath(got, 1)); err != nil {
		t.Fatalf("내부 파일 유실: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("TEMP 폴더가 남아 있음")
	}
}

func TestFinalizeWorkDirMarkdownSlugAndHash(t *testing.T) {
	chdirTemp(t)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.Local)
	dir, _ := NewWorkDir("r", now)
	got, err := FinalizeWorkDir(dir, "# 한글\n<!-- slug: doc_slug -->\n본문", now)
	if err != nil || filepath.Base(got) != "20261211_doc_slug" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	dir, _ = NewWorkDir("r2", now)
	hash := filepath.Base(dir)[9:16]
	got, err = FinalizeWorkDir(dir, "# 한글 제목\n본문", now)
	if err != nil || filepath.Base(got) != "20261211_"+hash {
		t.Fatalf("해시 폴백 got=%q err=%v", got, err)
	}
}

func TestFinalizeWorkDirUniqueSuffix(t *testing.T) {
	chdirTemp(t)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.Local)
	content := `{"slug":"same"}`
	d1, _ := NewWorkDir("a", now)
	writeStage1(t, d1, "first")
	f1, err := FinalizeWorkDir(d1, content, now)
	if err != nil {
		t.Fatal(err)
	}
	d2, _ := NewWorkDir("b", now)
	f2, err := FinalizeWorkDir(d2, content, now)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(f1) != "20261211_same" || filepath.Base(f2) != "20261211_same_2" {
		t.Fatalf("f1=%q f2=%q", f1, f2)
	}
	if b, _ := os.ReadFile(StagePlanPath(f1, 1)); string(b) != "first" {
		t.Fatal("첫 폴더 내용이 바뀜")
	}
}

func TestFinalizeWorkDirNonTempNoop(t *testing.T) {
	chdirTemp(t)
	dir := filepath.Join(config.PlansDir, "20261211_done")
	os.MkdirAll(dir, 0o755)
	got, err := FinalizeWorkDir(dir, `{"slug":"x"}`, time.Now())
	if err != nil || got != dir {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestWorkReadWriteRoundTrip(t *testing.T) {
	dir := t.TempDir()
	w := workflow.Work{
		Version: 1, ID: "20261211_x", Title: "t", CreatedAt: "2026-12-11T00:00:00Z", Origin: "build",
		Requirement: "r", Status: workflow.WorkActive,
		Stages: []workflow.WorkStage{{Index: 1, Title: "a", Status: workflow.StagePending}},
	}
	if err := WriteWork(dir, w); err != nil {
		t.Fatal(err)
	}
	got, err := ReadWork(dir)
	if err != nil || !reflect.DeepEqual(got, w) {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("tmp 잔존: %s", e.Name())
		}
	}
}

func TestListWorksFiltersAndOrders(t *testing.T) {
	root := t.TempDir()
	mk := func(name, body string, mod time.Time) {
		d := filepath.Join(root, name)
		os.MkdirAll(d, 0o755)
		if body == "" {
			return
		}
		p := filepath.Join(d, "work.json")
		os.WriteFile(p, []byte(body), 0o644)
		os.Chtimes(p, mod, mod)
	}
	now := time.Now()
	mk("20261201_old", `{"id":"old"}`, now.Add(-2*time.Hour))
	mk("20261202_new", `{"id":"new"}`, now.Add(-1*time.Hour))
	mk("20261203_abcdef0_TEMP", `{"id":"temp"}`, now)
	mk("20261204_nowork", "", now)
	mk("20261205_broken", `{not json`, now)
	os.WriteFile(filepath.Join(root, "AI_PLAN_x.json"), []byte("{}"), 0o644)

	list, err := ListWorks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Work.ID != "new" || list[1].Work.ID != "old" {
		t.Fatalf("list=%+v", list)
	}
	if list[0].Dir != filepath.Join(root, "20261202_new") {
		t.Fatalf("dir=%q", list[0].Dir)
	}
}

func TestIsTempPlanFileWorkNames(t *testing.T) {
	for p, want := range map[string]bool{
		"d/stage2_TEMP.json":                   true,
		"d/PLAN_TEMP.md":                       true,
		"d/stage2.json":                        false,
		"d/PLAN.md":                            false,
		"d/work.json":                          false,
		"p/AI_PLAN_20260101_abc1234_TEMP.json": true,
		"p/PLAN_20260101_abc1234_TEMP.md":      true,
		"p/AI_PLAN_20260101_done.json":         false,
	} {
		if got := IsTempPlanFile(p); got != want {
			t.Errorf("%s: got %v want %v", p, got, want)
		}
	}
}

func TestFinalStagePath(t *testing.T) {
	if FinalStagePath("d/stage2_TEMP.json") != "d/stage2.json" || FinalStagePath("d/PLAN_TEMP.md") != "d/PLAN.md" {
		t.Fatal("FinalStagePath")
	}
	if StagePlanPath("d", 3) != "d/stage3_TEMP.json" || PlanDocPathIn("d") != "d/PLAN_TEMP.md" {
		t.Fatal("경로 헬퍼")
	}
}

func TestWriteVerificationResultWork(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "stage2.json")
	v := Verdict{Passed: true, FoundBy: VerdictFoundJSON}
	p, err := WriteVerificationResult(plan, "r", v, 1, "", nil, time.Now(), "", nil, &ResultWork{Dir: "x/20261211_x", Stage: 2, Total: 3}, nil)
	if err != nil || filepath.Base(p) != "stage2_RESULT.json" {
		t.Fatalf("p=%q err=%v", p, err)
	}
	b, _ := os.ReadFile(p)
	if !regexp.MustCompile(`"work": "20261211_x"`).Match(b) || !regexp.MustCompile(`"stage": "2/3"`).Match(b) {
		t.Fatalf("work/stage 없음: %s", b)
	}
	p, _ = WriteVerificationResult(plan, "r", v, 1, "", nil, time.Now(), "", nil, nil, nil)
	b, _ = os.ReadFile(p)
	if regexp.MustCompile(`"work"|"stage"`).Match(b) {
		t.Fatalf("nil인데 키 존재: %s", b)
	}
}

func TestTempWorkDirDisposable(t *testing.T) {
	root := t.TempDir()
	mk := func(name string, files ...string) string {
		dir := filepath.Join(root, name)
		os.MkdirAll(dir, 0o755)
		for _, f := range files {
			os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644)
		}
		return dir
	}
	cases := []struct {
		dir  string
		want bool
	}{
		{mk("20261211_aaaaaaa_TEMP", "work.json", "work.json.tmp", "stage1_TEMP.json", "PLAN_TEMP.md", "stage1_TEMP.json.raw.txt"), true},
		{mk("20261211_bbbbbbb_TEMP"), true},
		{mk("20261211_ccccccc_TEMP", "work.json", "stage1.json", "stage1_RESULT.json"), false},
		{mk("20261211_ddddddd_TEMP", "work.json", "PLAN.md"), false},
		{mk("20261211_eeeeeee_TEMP", "notes.txt"), false},
		{mk("20261211_done", "work.json"), false}, // TEMP 이름이 아님
	}
	os.MkdirAll(filepath.Join(root, "20261211_fffffff_TEMP", "sub"), 0o755)
	cases = append(cases, struct {
		dir  string
		want bool
	}{filepath.Join(root, "20261211_fffffff_TEMP"), false})
	for _, c := range cases {
		if got := TempWorkDirDisposable(c.dir); got != c.want {
			t.Errorf("%s = %v, want %v", filepath.Base(c.dir), got, c.want)
		}
	}
}

// 첨부로 만든(origin attach + sourcePlanOrigin) TEMP 업무의 PLAN.md는 원본이 따로 있는 복사본이라
// 지워도 된다. PLAN 업무(origin plan)의 PLAN.md는 승인본이므로 계속 보호한다.
func TestTempWorkDirDisposableAttachCopy(t *testing.T) {
	root := t.TempDir()
	mk := func(name string, w workflow.Work, files ...string) string {
		dir := filepath.Join(root, name)
		os.MkdirAll(dir, 0o755)
		if err := WriteWork(dir, w); err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644)
		}
		return dir
	}
	cases := []struct {
		dir  string
		want bool
	}{
		{mk("20261211_aaaaaaa_TEMP", workflow.Work{Origin: "attach", SourcePlanOrigin: ".dev-flow/plans/PLAN_x.md"}, "PLAN.md", "stage1_TEMP.json"), true},
		{mk("20261211_bbbbbbb_TEMP", workflow.Work{Origin: "attach"}, "PLAN.md"), false},                                       // 원본 경로 없음
		{mk("20261211_ccccccc_TEMP", workflow.Work{Origin: "plan", SourcePlanOrigin: "x"}, "PLAN.md"), false},                  // PLAN 승인본
		{mk("20261211_ddddddd_TEMP", workflow.Work{Origin: "attach", SourcePlanOrigin: "x"}, "PLAN.md", "stage1.json"), false}, // 확정 단계
		{mk("20261211_eeeeeee_done", workflow.Work{Origin: "attach", SourcePlanOrigin: "x"}, "PLAN.md"), false},                // TEMP 아님
	}
	for _, c := range cases {
		if got := TempWorkDirDisposable(c.dir); got != c.want {
			t.Errorf("%s = %v, want %v", filepath.Base(c.dir), got, c.want)
		}
	}

	// work.json을 읽지 못하면(손상·비JSON) PLAN.md 예외를 적용하지 않고 승인본처럼
	// 보호한다 — isAttachCopyWork가 보수적으로 false를 돌려준다(과제2 ②).
	corrupt := mk("20261211_fffffff_TEMP", workflow.Work{Origin: "attach", SourcePlanOrigin: ".dev-flow/plans/PLAN_x.md"}, "PLAN.md", "stage1_TEMP.json")
	if err := os.WriteFile(filepath.Join(corrupt, workFileName), []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if TempWorkDirDisposable(corrupt) {
		t.Error("work.json이 손상된 폴더가 폴더째 삭제 가능으로 판정됨")
	}

	// PLAN.md가 심볼릭 링크면 일반 파일이 아니므로 폴더째 삭제를 거부한다 —
	// RemoveAll이 링크 대상까지 지우는 일은 없어야 한다(과제2 ⑤).
	linked := mk("20261211_ggggggg_TEMP", workflow.Work{Origin: "attach", SourcePlanOrigin: ".dev-flow/plans/PLAN_x.md"}, "stage1_TEMP.json")
	outside := filepath.Join(t.TempDir(), "PLAN.md")
	if err := os.WriteFile(outside, []byte("# original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(linked, "PLAN.md")); err != nil {
		t.Skipf("symlink 생성 불가 환경: %v", err)
	}
	if TempWorkDirDisposable(linked) {
		t.Error("심볼릭 링크 PLAN.md가 있는 폴더가 폴더째 삭제 가능으로 판정됨")
	}
}

// 재개 가능(중단된) TEMP 업무 판정 — 승인된 1단계 기획서가 남은 업무(문서 29 확장).
// 판정은 interruptedAt 필드에 의존하지 않는다 — 필드 없는 레거시 폴더도 인식되고,
// 0바이트·스키마 실패 기획서·active가 아닌 상태는 제외한다.
func TestResumableTempWork(t *testing.T) {
	root := t.TempDir()
	const validPlan = `{"title":"다국어 처리","summary":"S","tasks":[{"id":"T1"}]}`
	mk := func(name, workBody, planBody string) string {
		dir := filepath.Join(root, name)
		os.MkdirAll(dir, 0o755)
		if workBody != "" {
			os.WriteFile(filepath.Join(dir, "work.json"), []byte(workBody), 0o644)
		}
		if planBody != "" {
			os.WriteFile(filepath.Join(dir, "stage1_TEMP.json"), []byte(planBody), 0o644)
		}
		return dir
	}
	active := `{"version":1,"id":"w","createdAt":"2026-12-15T16:57:14+09:00","origin":"build","requirement":"R","status":"active","stages":[]}`
	cases := []struct {
		name string
		dir  string
		want bool
	}{
		{"legacy_active_valid", mk("20261215_5adb70c_TEMP", active, validPlan), true},
		{"interrupted_at_recorded", mk("20261216_aaaaaaa_TEMP", `{"version":1,"id":"w","status":"active","requirement":"R","interruptedAt":"2026-12-15T17:17:00+09:00"}`, validPlan), true},
		{"empty_plan", mk("20261216_bbbbbbb_TEMP", active, ""), false},
		{"zero_byte_plan", mk("20261216_bbbbbbb_TEMP", active, "\n"), false},
		{"invalid_plan", mk("20261216_ccccccc_TEMP", active, `{"summary":"스키마 실패"}`), false},
		{"plan_no_tasks", mk("20261216_ddddddd_TEMP", active, `{"title":"T","tasks":[]}`), false},
		{"status_planned", mk("20261216_eeeeeee_TEMP", `{"version":1,"id":"w","status":"planned","requirement":"R"}`, validPlan), false},
		{"status_abandoned", mk("20261216_fffffff_TEMP", `{"version":1,"id":"w","status":"abandoned","requirement":"R"}`, validPlan), false},
		{"status_done", mk("20261216_0123456_TEMP", `{"version":1,"id":"w","status":"done","requirement":"R"}`, validPlan), false},
		{"not_temp_name", mk("20261215_5adb70c", active, validPlan), false},
		{"no_work_json", mk("20261216_1234567_TEMP", "", validPlan), false},
		{"no_stage1_plan", mk("20261216_7654321_TEMP", active, ""), false},
	}
	for _, c := range cases {
		plan, ok := ResumableTempWork(c.dir)
		if ok != c.want {
			t.Errorf("%s: ok=%v, want %v", c.name, ok, c.want)
			continue
		}
		if ok && plan != filepath.Join(c.dir, "stage1_TEMP.json") {
			t.Errorf("%s: plan=%q, want stage1_TEMP.json 경로", c.name, plan)
		}
	}
}

// ListWorks는 기존 호출(옵션 없음)에서 결과가 변하지 않고, IncludeResumableTemp면
// 중단 TEMP 업무를 Resumable=true로 포함한다. work.json 제목이 비어 있으면 기획서
// 제목으로 표시용 제목(DisplayTitle)을 채운다 — 파일에는 쓰지 않는다.
func TestListWorksIncludesResumableTemp(t *testing.T) {
	root := t.TempDir()
	write := func(name, workBody, planBody string, mod time.Time) string {
		dir := filepath.Join(root, name)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "work.json"), []byte(workBody), 0o644)
		os.Chtimes(filepath.Join(dir, "work.json"), mod, mod)
		if planBody != "" {
			os.WriteFile(filepath.Join(dir, "stage1_TEMP.json"), []byte(planBody), 0o644)
		}
		return dir
	}
	now := time.Now()
	done := write("20261201_done", `{"id":"done","title":"확정 업무","status":"done"}`, "", now.Add(-3*time.Hour))
	res := write("20261202_aaaaaaa_TEMP", `{"id":"res","title":"","status":"active","requirement":"R"}`,
		`{"title":"중단 업무 제목","summary":"S","tasks":[{"id":"T1"}]}`, now.Add(-1*time.Hour))
	write("20261203_bbbbbbb_TEMP", `{"id":"nr","title":"","status":"active"}`, `{"summary":"스키마 실패"}`, now) // 재개 불가

	plain, err := ListWorks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) != 1 || plain[0].Dir != done {
		t.Fatalf("옵션 없는 호출 결과가 변함: %+v", plain)
	}

	list, err := ListWorks(root, ListWorksOptions{IncludeResumableTemp: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("list=%+v", list)
	}
	if list[0].Dir != res || !list[0].Resumable || list[0].DisplayTitle != "중단 업무 제목" {
		t.Fatalf("resumable 항목=%+v", list[0])
	}
	if list[1].Dir != done || list[1].Resumable {
		t.Fatalf("확정 업무 항목=%+v", list[1])
	}
}

// interruptedAt은 신규 중단 기록용 선택 필드다 — omitempty여야 기존 work.json 산출과
// 스키마 호환이 유지된다. (재개 가능 폴더의 housekeeping 보호 판정은
// internal/housekeeping/housekeeping_test.go TestPlanProtectsResumableTempWork가 담당한다.)
func TestWorkInterruptedAtOmitEmpty(t *testing.T) {
	b, err := json.Marshal(workflow.Work{Version: 1, ID: "x", Status: workflow.WorkActive})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "interruptedAt") {
		t.Fatalf("빈 값인데 interruptedAt 직렬화됨: %s", b)
	}
	b, err = json.Marshal(workflow.Work{Version: 1, ID: "x", Status: workflow.WorkActive, InterruptedAt: "2026-12-15T17:17:00+09:00"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"interruptedAt":"2026-12-15T17:17:00+09:00"`) {
		t.Fatalf("interruptedAt 누락: %s", b)
	}
}
