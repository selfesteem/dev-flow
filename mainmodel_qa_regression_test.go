package main

import (
	"context"
	"strconv"
	"testing"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// QA 회귀: 로컬 config의 architect 형태('... | tee {filename}')에서 cmd를
// 'false'로 바꾼 더미를 실제 실행하면 exit≠0이 보존되어, 기획서 검증 실패가
// 아니라 Architect crash 선택 UI([다시 시도]/[중단])로 진입해야 한다.
// 기존 구현은 tee가 exit 0을 반환해 기획서 스키마 실패로 오판했다.
func TestArchitectFalseWithTeeArgsReachesCrashChoice(t *testing.T) {
	m := setupPipelineTest(t)
	architect := config.AgentConfig{
		Cmd:  "false",
		Args: []string{"--print", "--dangerously-skip-permissions", `"{prompt}"`, "|", "tee", "{filename}"},
		// 사용자 정의 에이전트는 promptInput 미지정 시 "arg"다(기본 stdin 상속 안 함).
	}
	m.cfg.Agents["architect"] = architect

	// 실제 프로세스 실행 — '| tee {filename}'이 제거되어 exit 1이 그대로 전달된다.
	res, err := agent.RunCapture(context.Background(), architect, "요구사항")
	if err != nil {
		t.Fatalf("더미 architect 실행 실패: %v", err)
	}
	if res.ExitCode == 0 {
		t.Fatal("exit 코드 = 0 — tee가 크래시를 은폐했다")
	}

	m.wf.StartTask("원본 요구사항")
	m.wf.Stage = model.StageArchitect
	m.state.Stage = model.StageArchitect
	out, cmd := m.Update(model.AgentDoneMsg{
		ExitCode: res.ExitCode,
		Agent:    "claude",
		ErrorLog: "architect crash (exit " + strconv.Itoa(res.ExitCode) + ")",
	})
	m2 := out.(MainModel)
	if cmd != nil {
		t.Error("crash 시 자동 재시도 cmd가 반환되면 안 됨")
	}
	if m2.wf.PendingDecision != workflow.PendingCrash+":architect" {
		t.Errorf("PendingDecision = %q, want crash:architect", m2.wf.PendingDecision)
	}
	if !m2.layout.InputPanel.ButtonsVisible() {
		t.Error("[다시 시도]/[중단] 버튼이 표시되지 않음")
	}
	if !logHas(m2, "비정상 종료") {
		t.Errorf("crash 안내 로그 없음: %v", m2.layout.LogPanel.Content())
	}
}
