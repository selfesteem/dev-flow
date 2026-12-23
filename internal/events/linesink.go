package events

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/selfesteem/dev-flow/internal/agent"
)

// 실행 로그 파일 싱크 (Pre-flight Ruling 6): 실행 로그는
// logs/executions/{executionID}.log에 기록되며, 원본 라인과 화면 표시용
// 정제 라인을 분리 파일로 유지한다(브리프 3.10).
//   - {path}        : 미가공 원본 라인(ANSI 포함) — 전체 감사용
//   - {path}.display: 화면 표시용 정제 라인 — 사람이 읽는 용도

// lineFileSink는 agent.LineSink의 파일 구현체다.
// 라인 단위 append(열고/닫기)로 기록한다 — 크래시에도 기록이 유지되고
// 별도 Close 계약이 필요 없다. 기록 실패는 에이전트 실행에 영향을 주지
// 않도록 무시한다(best-effort).
type lineFileSink struct {
	rawPath     string
	displayPath string
	mu          sync.Mutex // stdout/stderr 스캐너 고루틴의 동시 접근 직렬화
}

// NewLineFileSink는 path(원본)와 path.display(정제)에 기록하는 싱크를 만든다.
func NewLineFileSink(path string) agent.LineSink {
	return &lineFileSink{rawPath: path, displayPath: path + ".display"}
}

func (s *lineFileSink) RawLine(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	appendLine(s.rawPath, line)
}

func (s *lineFileSink) DisplayLine(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	appendLine(s.displayPath, line)
}

func appendLine(path string, line string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}
