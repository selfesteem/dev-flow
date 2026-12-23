package workflow

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParseNextStagesVariants(t *testing.T) {
	cases := []struct {
		name, in string
		titles   []string
		warn     int
	}{
		{"objects", `{"next_stages":[{"title":"A","summary":"a"},{"name":"B","description":"b"}]}`, []string{"A", "B"}, 0},
		{"strings", `{"next_stages":["보관 기능","TUI 연동"]}`, []string{"보관 기능", "TUI 연동"}, 0},
		{"tasks summary", `{"next_stages":[{"stage":"C","tasks":["x",{"title":"y"}]}]}`, []string{"C"}, 0},
		{"no title", `{"next_stages":[{"summary":"제목 없음"},"D"]}`, []string{"D"}, 1},
		{"empty", `{"next_stages":[]}`, nil, 0},
		{"null", `{"next_stages":null}`, nil, 0},
		{"missing", `{"title":"x"}`, nil, 0},
		{"fenced", "```json\n{\"next_stages\":[\"E\"]}\n```", []string{"E"}, 0},
		{"not json", "그냥 텍스트", nil, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, warns := ParseNextStages(c.in)
			if len(got) != len(c.titles) {
				t.Fatalf("단계 수 = %d, want %d (%+v)", len(got), len(c.titles), got)
			}
			for i, s := range got {
				if s.Title != c.titles[i] {
					t.Errorf("title[%d] = %q, want %q", i, s.Title, c.titles[i])
				}
				if s.Index != i+2 {
					t.Errorf("index[%d] = %d, want %d", i, s.Index, i+2)
				}
				if s.Status != StagePending {
					t.Errorf("status[%d] = %q, want pending", i, s.Status)
				}
			}
			if len(warns) != c.warn {
				t.Errorf("warnings = %v, want %d개", warns, c.warn)
			}
		})
	}
	got, _ := ParseNextStages(`{"next_stages":[{"stage":"C","tasks":["x",{"title":"y"}]}]}`)
	if got[0].Summary != "x, y" {
		t.Errorf("Summary = %q, want %q", got[0].Summary, "x, y")
	}
}

func TestWorkFixStagesOnlyOnce(t *testing.T) {
	w := Work{}
	w.FixStages(WorkStage{Index: 1, Title: "1"}, []WorkStage{{Index: 2, Title: "2"}})
	if len(w.Stages) != 2 {
		t.Fatalf("첫 FixStages 후 단계 수 = %d", len(w.Stages))
	}
	w.FixStages(WorkStage{Index: 1, Title: "X"}, []WorkStage{{Index: 2, Title: "Y"}, {Index: 3, Title: "Z"}})
	if len(w.Stages) != 2 || w.Stages[0].Title != "1" || w.Stages[1].Title != "2" {
		t.Errorf("두 번째 FixStages가 목록을 바꿨다: %+v", w.Stages)
	}
}

func TestWorkCompleteStageTransitions(t *testing.T) {
	at := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	w := Work{Status: WorkPlanned}
	w.FixStages(WorkStage{Index: 1, Title: "a", Status: StagePending}, []WorkStage{{Index: 2, Title: "b", Status: StagePending}})
	w.CompleteStage(1, "stage1.json", "stage1_RESULT.json", at)
	if w.Status != WorkActive {
		t.Errorf("1 완료 후 Status = %q", w.Status)
	}
	n, ok := w.NextPendingStage()
	if !ok || n.Index != 2 {
		t.Errorf("Next = %+v, %v", n, ok)
	}
	if d, tot := w.Progress(); d != 1 || tot != 2 {
		t.Errorf("Progress = %d/%d", d, tot)
	}
	if w.Stages[0].Plan != "stage1.json" || w.Stages[0].Result != "stage1_RESULT.json" || w.Stages[0].CompletedAt == "" {
		t.Errorf("완료 기록 누락: %+v", w.Stages[0])
	}
	w.CompleteStage(2, "stage2.json", "stage2_RESULT.json", at)
	if w.Status != WorkDone {
		t.Errorf("2 완료 후 Status = %q", w.Status)
	}
	if _, ok := w.NextPendingStage(); ok {
		t.Error("완료 후 Next가 있다")
	}

	one := Work{}
	one.FixStages(WorkStage{Index: 1, Title: "a", Status: StagePending}, nil)
	one.CompleteStage(1, "p", "r", at)
	if one.Status != WorkDone {
		t.Errorf("1단계 업무 Status = %q", one.Status)
	}
}

func TestArchitectWorkSection(t *testing.T) {
	w := Work{Requirement: "원래 요구"}
	w.FixStages(WorkStage{Index: 1, Title: "첫째", Summary: "s1", Status: StageDone},
		[]WorkStage{{Index: 2, Title: "둘째", Summary: "s2", Status: StagePending}, {Index: 3, Title: "셋째", Status: StagePending}})
	sec := ArchitectWorkSection(w, 2, map[int]string{1: "요약1"})
	first := strings.SplitN(sec, "\n", 2)[0]
	want := "[진행 중 업무 — 전체 3단계 중 2단계를 구현하라. 단계 목록은 고정이며 다시 나누지 마라]"
	if first != want {
		t.Errorf("첫 줄 = %q", first)
	}
	if !strings.Contains(sec, "원래 요구사항: 원래 요구") {
		t.Error("원래 요구사항 누락")
	}
	pos := -1
	for _, m := range []string{"  1. (완료) ", "  2. (이번) ", "  3. (이후) "} {
		i := strings.Index(sec, m)
		if i < 0 || i <= pos {
			t.Fatalf("%q 순서/누락 오류\n%s", m, sec)
		}
		pos = i
	}
	if !strings.Contains(sec, "  - 1단계: 요약1") {
		t.Errorf("이전 단계 결과 누락\n%s", sec)
	}
	long := strings.Repeat("가", 1600)
	sec = ArchitectWorkSection(w, 2, map[int]string{1: long})
	if n := strings.Count(sec, "가"); n > 1500 || n == 0 {
		t.Errorf("요약 rune 수 = %d, 1500 이하여야 함", n)
	}
}

func TestStageRequirement(t *testing.T) {
	got := StageRequirement(Work{Title: "정리 기능"}, WorkStage{Index: 2, Title: "보관"})
	if got != "정리 기능 — 2단계: 보관" {
		t.Errorf("got %q", got)
	}
}

func TestWorkCompleteStageUnknownIndexNoop(t *testing.T) {
	at := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	empty := Work{Status: WorkActive}
	empty.CompleteStage(1, "p", "r", at)
	if empty.Status != WorkActive {
		t.Errorf("단계 없는 업무 Status = %q, want active(no-op)", empty.Status)
	}
	w := Work{Status: WorkActive, Stages: []WorkStage{{Index: 1, Status: StagePending}}}
	w.CompleteStage(3, "p", "r", at)
	if w.Status != WorkActive || w.Stages[0].Status != StagePending {
		t.Errorf("없는 단계 완료가 상태를 바꿈: %+v", w)
	}
}

func TestCompleteManually(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	w := Work{Status: WorkActive, Requirement: "원래 요구"}
	w.FixStages(
		WorkStage{Index: 1, Title: "첫째", Status: StageDone, Plan: "stage1.json", Result: "stage1_RESULT.json"},
		[]WorkStage{{Index: 2, Title: "둘째", Status: StagePending}, {Index: 3, Title: "셋째", Status: StagePending}},
	)
	got := w.CompleteManually(now)

	if got.Status != WorkDone {
		t.Errorf("Status = %q, want done", got.Status)
	}
	if got.Stages[0].Status != StageDone || got.Stages[0].Plan != "stage1.json" || got.Stages[0].Result != "stage1_RESULT.json" {
		t.Errorf("완료 단계가 바뀜: %+v", got.Stages[0])
	}
	for i, s := range got.Stages[1:] {
		if s.Status != StageSkipped {
			t.Errorf("Stages[%d].Status = %q, want skipped", i+1, s.Status)
		}
	}
	// skipped 단계에는 수동 완료 시각(now)이 completedAt으로 기록되고 완료 단계는 그대로다.
	wantAt := now.Format(time.RFC3339)
	if got.Stages[1].CompletedAt != wantAt || got.Stages[2].CompletedAt != wantAt {
		t.Errorf("skipped completedAt = [%q, %q], want %q", got.Stages[1].CompletedAt, got.Stages[2].CompletedAt, wantAt)
	}
	if got.Stages[0].CompletedAt != "" {
		t.Errorf("완료 단계 completedAt이 바뀜: %q", got.Stages[0].CompletedAt)
	}
	if n := got.Skipped(); n != 2 {
		t.Errorf("Skipped = %d, want 2", n)
	}
	if d, tot := got.Progress(); d != 1 || tot != 3 {
		t.Errorf("Progress = %d/%d, want 1/3(완료만 센다)", d, tot)
	}
	if _, ok := got.NextPendingStage(); ok {
		t.Error("수동 완료 후 NextPendingStage가 있다")
	}

	// 순수 함수 — 원본은 바뀌지 않는다.
	if w.Status != WorkActive || w.Stages[1].Status != StagePending || w.Stages[2].Status != StagePending {
		t.Errorf("원본 Work가 변경됨: status=%q stages=%+v", w.Status, w.Stages[1:])
	}

	// 단계가 비어 있는 planned 업무도 완료 처리할 수 있다(외부에서 끝낸 경우).
	empty := Work{Status: WorkPlanned, Requirement: "r"}
	done := empty.CompleteManually(now)
	if done.Status != WorkDone || len(done.Stages) != 0 || done.Skipped() != 0 {
		t.Errorf("빈 단계 업무 완료 = %+v", done)
	}
}

func TestNextPendingStageSkipsNonPending(t *testing.T) {
	w := Work{Status: WorkActive, Stages: []WorkStage{
		{Index: 1, Status: StageDone},
		{Index: 2, Status: StageSkipped},
		{Index: 3, Status: StagePending},
		{Index: 4, Status: StageStatus("weird")}, // 미래 버전 등 알 수 없는 값도 후보가 아니다
	}}
	s, ok := w.NextPendingStage()
	if !ok || s.Index != 3 {
		t.Errorf("Next = %+v, %v — done·skipped·unknown을 건너뛰어야 한다", s, ok)
	}
	all := Work{Status: WorkActive, Stages: []WorkStage{
		{Index: 1, Status: StageDone},
		{Index: 2, Status: StageSkipped},
	}}
	if _, ok := all.NextPendingStage(); ok {
		t.Error("남은 pending이 없는데 Next가 있다")
	}
}

// TestWorkJSONStatusCompat는 구형 work.json(pending/done만)이 그대로 해석되고,
// "skipped"와 알 수 없는 상태 값이 파서를 깨뜨리지 않고 추가 로드된다는 하위호환 계약이다.
func TestWorkJSONStatusCompat(t *testing.T) {
	old := `{"version":1,"id":"w","title":"T","status":"active","stages":[` +
		`{"index":1,"title":"a","status":"done","plan":"stage1.json"},` +
		`{"index":2,"title":"b","status":"pending"}]}`
	var w Work
	if err := json.Unmarshal([]byte(old), &w); err != nil {
		t.Fatalf("구형 JSON 해석 실패: %v", err)
	}
	if w.Status != WorkActive || w.Stages[0].Status != StageDone || w.Stages[1].Status != StagePending {
		t.Errorf("구형 값 해석 = %+v", w)
	}
	if s, ok := w.NextPendingStage(); !ok || s.Index != 2 {
		t.Errorf("구형 JSON Next = %+v, %v", s, ok)
	}

	withSkipped := `{"version":1,"id":"w","title":"T","status":"done","stages":[` +
		`{"index":1,"status":"done"},{"index":2,"status":"skipped"},{"index":3,"status":"weird"}]}`
	var w2 Work
	if err := json.Unmarshal([]byte(withSkipped), &w2); err != nil {
		t.Fatalf("skipped·unknown JSON 해석 실패: %v", err)
	}
	if w2.Status != WorkDone || w2.Stages[1].Status != StageSkipped || w2.Stages[2].Status != "weird" {
		t.Errorf("새 값 해석 = %+v", w2)
	}
	if n := w2.Skipped(); n != 1 {
		t.Errorf("Skipped = %d, want 1(unknown은 세지 않는다)", n)
	}
	if s, ok := w2.NextPendingStage(); ok {
		t.Errorf("done·skipped·unknown만 있는데 Next = %+v", s)
	}

	// skipped가 포함된 Work는 저장·재로딩 round-trip에서 값을 유지한다.
	b, err := json.Marshal(w2)
	if err != nil {
		t.Fatal(err)
	}
	var w3 Work
	if err := json.Unmarshal(b, &w3); err != nil || w3.Skipped() != 1 || w3.Status != WorkDone {
		t.Fatalf("round-trip = %+v err=%v", w3, err)
	}
}
