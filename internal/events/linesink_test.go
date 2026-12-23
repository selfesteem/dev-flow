package events

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/agent"
)

// Stage4 T2 — 실행 로그 파일 싱크 (Pre-flight Ruling 6):
// logs/executions/{executionID}.log에 원본 라인과 정제(화면용) 라인을
// 분리 기록한다. agent.LineSink 구현은 events가 제공한다(agent→events 의존 회피).

func TestNewLineFileSinkDualRecording(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "executions", "exec_1700000000_ab3f.log")
	var ls agent.LineSink = NewLineFileSink(path)

	ls.RawLine("raw \x1b[31mcolored\x1b[0m line")
	ls.DisplayLine("clean line")

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("원본 파일 읽기 실패: %v", err)
	}
	if !strings.Contains(string(raw), "\x1b[31m") || !strings.Contains(string(raw), "colored") {
		t.Errorf("원본 라인이 ANSI와 함께 기록되지 않음: %q", raw)
	}

	display, err := os.ReadFile(path + ".display")
	if err != nil {
		t.Fatalf("정제 파일 읽기 실패: %v", err)
	}
	if strings.ContainsRune(string(display), '\x1b') {
		t.Errorf("정제 파일에 ANSI 잔존: %q", display)
	}
	if !strings.Contains(string(display), "clean line") {
		t.Errorf("정제 파일에 내용 없음: %q", display)
	}
}

func TestNewLineFileSinkAppendsAcrossCalls(t *testing.T) {
	path := filepath.Join(t.TempDir(), "exec.log")
	ls := NewLineFileSink(path)

	ls.DisplayLine("one")
	ls.DisplayLine("two")

	data, _ := os.ReadFile(path + ".display")
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != 2 || lines[0] != "one" || lines[1] != "two" {
		t.Errorf("append 보장 실패: %q", lines)
	}
}

// 컴파일 타임 계약: events 싱크가 agent.LineSink를 만족한다.
var _ agent.LineSink = NewLineFileSink("x")
