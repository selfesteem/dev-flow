package main

import (
	"os"
	"strings"

	"github.com/selfesteem/dev-flow/internal/usage"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// usageSources는 실제 사용자 환경의 CLI 기록 위치다. 테스트는 이 변수를 바꿔 임시 경로를 쓴다.
var usageSources = func() usage.Sources {
	cwd, _ := os.Getwd()
	return usage.Sources{
		ClaudeProjectDirs: usage.DefaultClaudeProjectDirs(),
		OpenCodeDB:        usage.DefaultOpenCodeDB(),
		Cwd:               cwd,
	}
}

// runRole은 실행 기록의 단계·에이전트 이름을 설정 역할 키로 바꾼다
// (Architect 단계는 PLAN 작업이면 planner, Builder 실행 이름은 역사적으로 "opencode").
func runRole(kind workflow.StepKind, agentName string) string {
	switch kind {
	case workflow.StepArchitect:
		if agentName == "planner" {
			return "planner"
		}
		return "architect"
	case workflow.StepBuilder:
		return "builder"
	case workflow.StepVerifier:
		return "verifier"
	}
	return string(kind)
}

// usageReport는 이번 작업의 실행 기록을 역할별 토큰 사용량으로 집계한다.
// 수집 실패는 Report.Notes에만 남고 완료 흐름을 막지 않는다.
func (m MainModel) usageReport() *usage.Report {
	kinds := map[string]workflow.StepKind{}
	for _, s := range m.wf.Steps {
		kinds[s.ID] = s.Kind
	}
	var execs []usage.Execution
	for _, ex := range m.wf.Executions {
		kind, ok := kinds[ex.StepID]
		if !ok {
			// 세션 복구 등으로 Step이 없으면 ID 규칙(step_{kind}_{n})에서 종류를 읽는다.
			kind = workflow.StepKind(strings.SplitN(strings.TrimPrefix(ex.StepID, "step_"), "_", 2)[0])
		}
		role := runRole(kind, ex.Agent)
		cmd := ex.Cmd
		if cmd == "" { // 이 필드 도입 전 세션에서 복구된 실행
			cmd = m.cfg.Agents[role].Cmd
		}
		execs = append(execs, usage.Execution{Role: role, Cmd: cmd, Start: ex.StartedAt, End: ex.EndedAt})
	}
	return usage.Collect(usageSources(), execs)
}
