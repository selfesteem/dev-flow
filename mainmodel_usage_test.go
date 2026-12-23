package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/usage"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

func TestRunRole(t *testing.T) {
	cases := []struct {
		kind  workflow.StepKind
		agent string
		want  string
	}{
		{workflow.StepArchitect, "claude", "architect"},
		{workflow.StepArchitect, "planner", "planner"},
		{workflow.StepBuilder, "opencode", "builder"},
		{workflow.StepVerifier, "verifier", "verifier"},
	}
	for _, c := range cases {
		if got := runRole(c.kind, c.agent); got != c.want {
			t.Errorf("runRole(%s,%s)=%s want %s", c.kind, c.agent, got, c.want)
		}
	}
}

// 실행 시작 시 실제 CLI 명령(대체 전환 반영)이 실행 기록에 남는다.
func TestBeginAgentRunRecordsCmd(t *testing.T) {
	m, _ := seedVerifierFallback(t)
	m.wf.Fallback.Advance("verifier", workflow.FallbackUsage, 3) // 두 번째 후보(agy GPT-OSS)
	_ = m.beginAgentRun(workflow.StepVerifier, "verifier")
	ex := m.wf.Executions[len(m.wf.Executions)-1]
	if ex.Cmd != m.activeAgent("verifier").Cmd || ex.Cmd == "" {
		t.Fatalf("Cmd = %q, want %q", ex.Cmd, m.activeAgent("verifier").Cmd)
	}
}

// 역할별 사용량: claude 기록은 Architect 구간만 집계되고, 미지원 CLI(agy)는 notes에 남는다.
func TestUsageReportByRole(t *testing.T) {
	m := seedStage(t, model.StageVerifier)
	cwd := t.TempDir()
	root := t.TempDir()
	dir := filepath.Join(root, usage.ClaudeProjectDirName(cwd))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now().Add(-time.Hour)
	line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"cwd":%q,"requestId":"r1","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":10,"output_tokens":20,"cache_creation_input_tokens":30,"cache_read_input_tokens":40}}}`+"\n",
		t0.Add(time.Second).UTC().Format(time.RFC3339Nano), cwd)
	if err := os.WriteFile(filepath.Join(dir, "s.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := usageSources
	usageSources = func() usage.Sources {
		return usage.Sources{ClaudeProjectDirs: []string{root}, OpenCodeDB: filepath.Join(root, "none.db"), Cwd: cwd}
	}
	t.Cleanup(func() { usageSources = orig })

	m.wf.StartTask("req")
	a := m.wf.RecordExecution(workflow.StepArchitect, "claude", t0)
	m.wf.SetExecutionCmd(a.ID, "claude")
	m.wf.FinishExecution(a.ID, t0.Add(10*time.Second), 0, "", "")
	v := m.wf.RecordExecution(workflow.StepVerifier, "verifier", t0.Add(time.Minute))
	m.wf.SetExecutionCmd(v.ID, "agy")
	m.wf.FinishExecution(v.ID, t0.Add(2*time.Minute), 0, "", "")

	r := m.usageReport()
	if r == nil || r.Roles["architect"] == nil || r.Roles["architect"].TotalTokens != 100 {
		t.Fatalf("architect usage: %+v", r)
	}
	if r.Roles["verifier"].CLI != "agy" || r.Roles["verifier"].Measured != 0 {
		t.Errorf("verifier usage: %+v", r.Roles["verifier"])
	}
	if len(r.Notes) == 0 {
		t.Error("미지원 CLI 안내가 notes에 없음")
	}
}
