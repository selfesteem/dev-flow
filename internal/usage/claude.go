package usage

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultClaudeProjectDirs는 Claude Code 기록 루트 후보다.
// CLAUDE_CONFIG_DIR(쉼표로 여러 개 가능)가 있으면 그 아래 projects만 쓴다.
func DefaultClaudeProjectDirs() []string {
	if v := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); v != "" {
		var dirs []string
		for _, d := range strings.Split(v, ",") {
			if d = strings.TrimSpace(d); d != "" {
				dirs = append(dirs, filepath.Join(d, "projects"))
			}
		}
		return dirs
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{
		filepath.Join(home, ".claude", "projects"),
		filepath.Join(home, ".config", "claude", "projects"),
	}
}

// ClaudeProjectDirName은 Claude Code가 작업 디렉터리를 기록 폴더 이름으로 바꾸는 규칙이다
// (영문자·숫자 외 문자는 모두 '-', 예: /var/tmp/my.proj → -var-tmp-my-proj).
func ClaudeProjectDirName(cwd string) string {
	b := []byte(cwd)
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			b[i] = '-'
		}
	}
	return string(b)
}

type claudeLine struct {
	Type        string `json:"type"`
	Timestamp   string `json:"timestamp"`
	Cwd         string `json:"cwd"`
	RequestID   string `json:"requestId"`
	IsSidechain bool   `json:"isSidechain"`
	Message     *struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *struct {
			Input      int64 `json:"input_tokens"`
			Output     int64 `json:"output_tokens"`
			CacheWrite int64 `json:"cache_creation_input_tokens"`
			CacheRead  int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// CollectClaude는 cwd에 해당하는 Claude Code 기록(jsonl)에서 구간 안의 응답 사용량을 합산한다.
// 같은 응답이 콘텐츠 블록마다 여러 줄로 기록되므로 message.id+requestId로 중복을 제거한다.
func CollectClaude(projectDirs []string, cwd string, windows []Window) (Tokens, error) {
	var t Tokens
	if len(windows) == 0 {
		return t, nil
	}
	minStart := windows[0].Start
	for _, w := range windows {
		if w.Start.Before(minStart) {
			minStart = w.Start
		}
	}
	cwds := cwdCandidates(cwd)
	seen := map[string]bool{}
	sidechains := map[string]bool{}
	found := false
	for _, root := range projectDirs {
		visited := map[string]bool{}
		for _, c := range cwds {
			dir := filepath.Join(root, ClaudeProjectDirName(c))
			if visited[dir] {
				continue
			}
			visited[dir] = true
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				continue
			}
			found = true
			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
					return nil
				}
				info, err := d.Info()
				if err != nil || info.ModTime().Before(minStart) {
					return nil // 구간 시작 전에 마지막으로 쓰인 파일은 볼 필요 없음
				}
				scanClaudeFile(path, cwds, windows, seen, sidechains, &t)
				return nil
			})
		}
	}
	t.SubagentSessions = len(sidechains)
	if !found {
		return t, errors.New("기록 폴더 없음")
	}
	return t, nil
}

func scanClaudeFile(path string, cwds []string, windows []Window, seen, sidechains map[string]bool, t *Tokens) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 256*1024)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && strings.Contains(string(line[:min(len(line), 4096)]), `"assistant"`) {
			addClaudeLine(path, line, cwds, windows, seen, sidechains, t)
		}
		if err == io.EOF || err != nil {
			return
		}
	}
}

func addClaudeLine(path string, line []byte, cwds []string, windows []Window, seen, sidechains map[string]bool, t *Tokens) {
	var l claudeLine
	if json.Unmarshal(line, &l) != nil || l.Type != "assistant" || l.Message == nil || l.Message.Usage == nil {
		return
	}
	if l.Message.Model == "<synthetic>" {
		return // CLI가 만든 가짜 응답(인증 실패 등) — API 호출 아님
	}
	if l.Cwd != "" && !containsStr(cwds, l.Cwd) {
		return
	}
	ts, err := time.Parse(time.RFC3339Nano, l.Timestamp)
	if err != nil || !inAny(windows, ts) {
		return
	}
	if l.Message.ID != "" || l.RequestID != "" {
		k := l.Message.ID + ":" + l.RequestID
		if seen[k] {
			return
		}
		seen[k] = true
	}
	u := l.Message.Usage
	t.Input += u.Input
	t.Output += u.Output
	t.CacheWrite += u.CacheWrite
	t.CacheRead += u.CacheRead
	t.Calls++
	t.addModel(l.Message.Model)
	if l.IsSidechain {
		sidechains[path] = true // 서브에이전트는 별도 jsonl 파일로 기록된다
	}
}

// cwdCandidates는 원래 경로와 심볼릭 링크를 푼 경로를 함께 돌려준다(CLI마다 기록하는 형태가 다를 수 있음).
func cwdCandidates(cwd string) []string {
	out := []string{cwd}
	if real, err := filepath.EvalSymlinks(cwd); err == nil && real != cwd {
		out = append(out, real)
	}
	return out
}

func inAny(ws []Window, t time.Time) bool {
	for _, w := range ws {
		if w.contains(t) {
			return true
		}
	}
	return false
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
