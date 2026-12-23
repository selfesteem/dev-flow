package agent

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/model"
)

// The testdata/claude_*.jsonl samples were recorded from the Claude Code CLI
// talking to a local stand-in for the API (no account, no real model), then
// trimmed. testVerdict and the texts below are what text mode printed for the
// same scripted answers.
const testVerdict = "{\"passed\": true,\n \"issues\": [], \"evidence\": \"ok\"}"

func readSample(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

// feedAll returns the progress texts and the answer lines of a stream.
func feedAll(s *claudeStream, lines []string) (progress, answer []string) {
	for _, l := range lines {
		for _, out := range s.feed(l) {
			if out.Progress {
				progress = append(progress, out.Text)
			} else {
				answer = append(answer, out.Text)
			}
		}
	}
	return progress, answer
}

func TestClaudeLiveArgs(t *testing.T) {
	flags := []string{"--output-format", "stream-json", "--verbose", "--include-partial-messages"}
	cases := []struct {
		name string
		cmd  string
		args []string
		want []string // nil = left alone
	}{
		{"old saved config", "claude", []string{"--print", "--dangerously-skip-permissions", "{prompt}"},
			append(append([]string{}, flags...), "--print", "--dangerously-skip-permissions", "{prompt}")},
		{"absolute path and -p", "/usr/local/bin/claude", []string{"--model", "opus", "-p", "{prompt}"},
			append(append([]string{"--model", "opus"}, flags...), "-p", "{prompt}")},
		{"verbose not repeated", "claude", []string{"--verbose", "--print"},
			[]string{"--verbose", "--output-format", "stream-json", "--include-partial-messages", "--print"}},
		{"own format", "claude", []string{"--print", "--output-format", "text"}, nil},
		{"own format with =", "claude", []string{"--print", "--output-format=json"}, nil},
		{"own schema", "claude", []string{"--print", "--json-schema", "{}"}, nil},
		{"not print mode", "claude", []string{"{prompt}"}, nil},
		{"another command", "opencode", []string{"--print"}, nil},
		{"wrapper with its own name", "claude-proxy", []string{"--print"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := claudeLiveArgs(c.cmd, c.args)
			if ok != (c.want != nil) || (ok && !reflect.DeepEqual(got, c.want)) {
				t.Errorf("claudeLiveArgs = %v, %v; want %v", got, ok, c.want)
			}
		})
	}
}

// Every built-in Claude preset gets live output on screen and keeps its plan
// file and stdin prompt; the same config without Live is unchanged.
func TestBuildCommandLiveForClaudePresets(t *testing.T) {
	for _, role := range config.AgentRoles {
		cfg, ok := config.AgentPreset(role, "claude")
		if !ok {
			t.Fatalf("no claude preset for %s", role)
		}
		req := RunRequest{Prompt: "p", Filename: "plans/A.json", AgentKey: role}
		plain, err := DefaultAdapter.BuildCommand(cfg, req)
		if err != nil {
			t.Fatal(err)
		}
		req.Live = true
		live, err := DefaultAdapter.BuildCommand(cfg, req)
		if err != nil {
			t.Fatal(err)
		}
		if plain.ClaudeStream || strings.Contains(strings.Join(plain.Args, " "), "stream-json") {
			t.Errorf("%s: background run must keep plain output: %v", role, plain.Args)
		}
		if !live.ClaudeStream || !strings.Contains(strings.Join(live.Args, " "), "--output-format stream-json --verbose --include-partial-messages") {
			t.Errorf("%s: live flags missing: %v", role, live.Args)
		}
		if !reflect.DeepEqual(live.PlainArgs, plain.Args) || live.OutputFile != plain.OutputFile || string(live.StdinData) != "p" {
			t.Errorf("%s: live spec differs beyond the flags: %+v", role, live)
		}
	}
}

// A pipe hands stdout to another program, which expects the text it always got.
func TestBuildCommandLiveLeavesPipesAlone(t *testing.T) {
	cfg := config.AgentConfig{Cmd: "claude", Args: []string{"--print", "{prompt}", "|", "grep", "x"}}
	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "p", Live: true})
	if err != nil {
		t.Fatal(err)
	}
	if spec.ClaudeStream || strings.Contains(strings.Join(spec.Args, " "), "stream-json") {
		t.Errorf("live flags added: %v", spec.Args)
	}
}

// A Builder set to claude by hand inherits usePty=true from the default
// Builder; events are read from a pipe instead.
func TestBuildCommandLiveUsesPipeInsteadOfPty(t *testing.T) {
	cfg := config.AgentConfig{Cmd: "claude", Args: []string{"--print", "{prompt}"}, UsePty: true}
	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "p", Live: true})
	if err != nil {
		t.Fatal(err)
	}
	if !spec.ClaudeStream || spec.UsePty || spec.Args[len(spec.Args)-1] != "p" {
		t.Errorf("spec = %+v", spec)
	}
	cfg.PromptInput = config.PromptInputStdin
	if _, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "p", Live: true}); err == nil {
		t.Error("stdin with usePty must still be rejected")
	}
	cfg = config.AgentConfig{Cmd: "opencode", Args: []string{"run", "{prompt}"}, UsePty: true}
	if spec, _ := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "p", Live: true}); !spec.UsePty {
		t.Error("opencode lost its PTY")
	}
}

func TestClaudeStreamSamples(t *testing.T) {
	cases := []struct {
		file     string
		progress []string
		answer   string
	}{
		{"claude_success.jsonl", []string{
			"먼저 파일을 볼게요.",
			"  📖 읽기 a.go",
			"  💻 실행 echo VERIFICATION_PASSED; echo 'usage limit reached'",
			"  📝 수정 a.go",
			"{\"passed\": true,",
			" \"issues\": [], \"evidence\": \"ok\"}",
		}, testVerdict},
		{"claude_usage_limit.jsonl", []string{"API Error: 400 You've hit your session limit"},
			"API Error: 400 You've hit your session limit"},
		{"claude_api_retry.jsonl", []string{
			"  ⏳ API 재시도 1/1 (authentication_failed)",
			"Failed to authenticate. API Error: 401 bad key",
		}, "Failed to authenticate. API Error: 401 bad key"},
		{"claude_max_turns.jsonl", []string{
			"먼저 파일을 볼게요.",
			"  📖 읽기 a.go",
			"  💻 실행 echo VERIFICATION_PASSED; echo 'usage limit reached'",
		}, "Error: Reached maximum number of turns (2)"},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			var s claudeStream
			progress, answer := feedAll(&s, readSample(t, c.file))
			if !reflect.DeepEqual(progress, c.progress) {
				t.Errorf("progress = %q\nwant %q", progress, c.progress)
			}
			if got := strings.Join(answer, "\n"); got != c.answer {
				t.Errorf("answer = %q, want %q", got, c.answer)
			}
			if got := strings.Join(s.fileLines(), "\n"); got != c.answer {
				t.Errorf("file = %q, want %q", got, c.answer)
			}
		})
	}
}

func TestClaudeStreamToolLines(t *testing.T) {
	s := claudeStream{started: true, cwd: "/work/project"}
	tool := func(parent, name, input string) string {
		return `{"type":"assistant","parent_tool_use_id":` + parent + `,"message":{"content":[{"type":"tool_use","name":"` + name + `","input":` + input + `}]}}`
	}
	cases := []struct{ line, want string }{
		{tool("null", "Write", `{"file_path":"/work/project/src/b.go"}`), "  🆕 작성 src/b.go"},
		{tool("null", "Read", `{"file_path":"/etc/hosts"}`), "  📖 읽기 /etc/hosts"},
		{tool("null", "Read", `{"file_path":"/work/project2/a.go"}`), "  📖 읽기 /work/project2/a.go"},
		{tool("null", "Bash", `{"command":"go test ./...\ngo vet ./..."}`), "  💻 실행 go test ./... …"},
		{tool("null", "Bash", `{"command":"echo \u001b[31mred\u001b[0m\u0007"}`), "  💻 실행 echo red"},
		{tool("null", "Grep", `{"pattern":"func main","path":"/work/project/cmd"}`), "  🔍 검색 func main (cmd)"},
		{tool("null", "WebSearch", `{"query":"go 1.27"}`), "  🌐 웹 go 1.27"},
		{tool("null", "Agent", `{"description":"look around"}`), "  🤖 하위 작업 look around"},
		{tool(`"toolu_1"`, "Read", `{"file_path":"/work/project/a.go"}`), "  ↳ 📖 읽기 a.go"},
		{tool("null", "NewTool", `{"n":1}`), "  🔧 NewTool"},
		{tool("null", "Bash", `{"command":42}`), "  💻 실행 "},
	}
	for _, c := range cases {
		got := s.feed(c.line)
		if len(got) != 1 || got[0].Text != c.want || !got[0].Progress {
			t.Errorf("feed(%s) = %+v, want %q", c.line, got, c.want)
		}
	}
	long := s.feed(tool("null", "Bash", `{"command":"`+strings.Repeat("가", 500)+`"}`))[0].Text
	if n := len([]rune(long)); n > liveDetailMax+20 {
		t.Errorf("long command not shortened: %d runes", n)
	}
}

// What the decoder does not know must neither fail nor leak into the answer.
func TestClaudeStreamUnknownAndDamaged(t *testing.T) {
	var s claudeStream
	progress, answer := feedAll(&s, []string{
		`{"type":"system","subtype":"init","cwd":"/work/project"}`,
		`{"type":"brand_new_event","payload":{"passed":true}}`,
		`{"type":"system","subtype":"brand_new"}`,
		`{"type":"assistant","message":{"content":"not a list"}}`,
		`{"type":"assistant","message":{"content":[{"type":"brand_new_block","text":"x"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"{\"passed\": true`, // cut off
		`warning: from a wrapper`,
		`{"type":"result","subtype":"success","result":"final"}`,
	})
	if len(progress) != 1 || !strings.HasPrefix(progress[0], "  해석하지 못한 출력: ") {
		t.Errorf("progress = %q", progress)
	}
	if !reflect.DeepEqual(answer, []string{"warning: from a wrapper", "final"}) {
		t.Errorf("answer = %q", answer)
	}
	if got := s.fileLines(); !reflect.DeepEqual(got, []string{"final"}) {
		t.Errorf("file = %q", got)
	}
}

// Text mode prints the answer of every turn, so all of them are kept.
func TestClaudeStreamSeveralResults(t *testing.T) {
	var s claudeStream
	feedAll(&s, []string{
		`{"type":"result","subtype":"success","result":"first"}`,
		`{"type":"system","subtype":"task_notification"}`,
		`{"type":"result","subtype":"success","result":"second\nline"}`,
	})
	if got := s.fileLines(); !reflect.DeepEqual(got, []string{"first", "second", "line"}) {
		t.Errorf("file = %q", got)
	}
}

// A line longer than the limit must be drained: the lines after it still arrive.
func TestReadLongLines(t *testing.T) {
	in := "a\n" + strings.Repeat("x", 300_000) + "\nb\r\n\nlast"
	var got []string
	readLongLines(strings.NewReader(in), 200_000, func(l string, skipped bool) {
		if skipped {
			l = "SKIPPED" + l
		}
		got = append(got, l)
	})
	if want := []string{"a", "SKIPPED", "b", "", "last"}; !reflect.DeepEqual(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// captureModel collects what the engine sends to the TUI.
type captureModel struct{ msgs chan tea.Msg }

func (m captureModel) Init() tea.Cmd { return nil }
func (m captureModel) View() string  { return "" }
func (m captureModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg.(type) {
	case model.AgentOutputMsg, model.AgentActivityMsg, model.AgentDoneMsg:
		m.msgs <- msg
	}
	return m, nil
}

type liveRun struct {
	progress, answer, stderr []string
	unshown                  []string // answer lines the screen still has to print
	done                     []model.AgentDoneMsg
	log                      string
}

// runFakeClaude runs script as a command named "claude" through the same path
// the TUI uses, with the architect-style '| tee {filename}' config.
func runFakeClaude(t *testing.T, script string) (liveRun, string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in is Unix only")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nD='"+dir+"'\necho \"$*\" >> \"$D/args\"\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	plan := filepath.Join(dir, "plan.json")
	cfg := config.AgentConfig{Cmd: bin, Args: []string{"--print", "{prompt}", "|", "tee", "{filename}"}, PromptInput: config.PromptInputStdin}

	msgs := make(chan tea.Msg, 1000)
	p := tea.NewProgram(captureModel{msgs}, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer(), tea.WithoutSignalHandler())
	stopped := make(chan struct{})
	go func() { defer close(stopped); _, _ = p.Run() }()
	prev := programInstance
	SetProgram(p)
	defer func() {
		SetProgram(prev)
		p.Quit()
		<-stopped
	}()

	sink := &executeSink{}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		RunAgentContext(context.Background(), cfg, "the prompt", plan, "claude", sink)()
	}()
	select {
	case <-finished:
	case <-time.After(20 * time.Second):
		KillActiveProcess()
		t.Fatal("run did not finish")
	}

	var r liveRun
	for len(r.done) == 0 || len(msgs) > 0 {
		select {
		case msg := <-msgs:
			switch msg := msg.(type) {
			case model.AgentDoneMsg:
				r.done = append(r.done, msg)
			case model.AgentOutputMsg:
				switch {
				case msg.IsStderr:
					r.stderr = append(r.stderr, msg.Line)
				case msg.Progress:
					r.progress = append(r.progress, msg.Line)
				default:
					r.answer = append(r.answer, msg.Line)
					if !msg.Shown {
						r.unshown = append(r.unshown, msg.Line)
					}
				}
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no AgentDoneMsg")
		}
	}
	r.log = sink.lines()
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	content, _ := os.ReadFile(plan)
	return r, string(content), string(args)
}

func TestLiveRunWritesOnlyTheAnswer(t *testing.T) {
	sample, err := filepath.Abs("testdata/claude_success.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	r, file, args := runFakeClaude(t, "cat > /dev/null\ncat '"+sample+"'\n")

	if file != testVerdict+"\n" {
		t.Errorf("output file = %q, want the answer only", file)
	}
	if !strings.Contains(args, "stream-json") {
		t.Errorf("args = %q", args)
	}
	if got := strings.Join(r.answer, "\n"); got != testVerdict {
		t.Errorf("answer = %q", got)
	}
	if len(r.unshown) != 0 {
		t.Errorf("answer would be printed twice: %q", r.unshown)
	}
	if v := ParseVerdict(r.answer); !v.Passed || v.FoundBy != VerdictFoundJSON {
		t.Errorf("verdict = %+v", v)
	}
	if len(r.progress) != 6 {
		t.Errorf("progress = %q", r.progress)
	}
	for _, s := range []string{r.log, strings.Join(r.progress, "\n")} {
		if strings.Contains(s, `"type"`) || strings.Contains(s, "stream_event") {
			t.Errorf("event JSON leaked: %q", s)
		}
	}
	if !strings.Contains(r.log, testVerdict) || !strings.Contains(r.log, "📖 읽기 a.go") {
		t.Errorf("execution log = %q", r.log)
	}
	if len(r.done) != 1 || r.done[0].ExitCode != 0 {
		t.Errorf("done = %+v", r.done)
	}
}

// An older Claude Code rejects the flags: run once more the previous way.
func TestLiveRunFallsBackWhenFlagsRejected(t *testing.T) {
	r, file, args := runFakeClaude(t, `case "$*" in *output-format*) echo "error: unknown option '--output-format'" >&2; exit 1;; esac
cat
echo
echo '{"title": "plan"}'
`)
	if file != "the prompt\n{\"title\": \"plan\"}\n" {
		t.Errorf("output file = %q", file)
	}
	if n := strings.Count(args, "\n"); n != 2 || !strings.HasSuffix(args, "\n--print\n") {
		t.Errorf("runs = %q", args)
	}
	if len(r.done) != 1 || r.done[0].ExitCode != 0 || r.done[0].ErrorLog != "" {
		t.Errorf("done = %+v, want one clean finish", r.done)
	}
	if len(r.progress) != 1 || !strings.Contains(r.progress[0], "실시간 출력을 지원하지 않아") {
		t.Errorf("progress = %q", r.progress)
	}
}

// Any other failure is reported once and not run again.
func TestLiveRunDoesNotRepeatOtherFailures(t *testing.T) {
	r, _, args := runFakeClaude(t, "echo 'You have hit your limit' >&2\nexit 3\n")
	if strings.Count(args, "\n") != 1 {
		t.Errorf("runs = %q, want 1", args)
	}
	if len(r.done) != 1 || r.done[0].ExitCode != 3 || !strings.Contains(r.done[0].ErrorLog, "hit your limit") {
		t.Errorf("done = %+v", r.done)
	}
}

// A wrapper that ignores the flags prints plain text, or the plan as one JSON
// line — even one with a "type" key of its own.
func TestLiveRunKeepsPlainOutput(t *testing.T) {
	for _, out := range []string{"# title\n\nbody", `{"title":"plan","tasks":["a"]}`, `{"type":"feature","title":"plan"}`} {
		r, file, _ := runFakeClaude(t, "cat > /dev/null\ncat <<'X'\n"+out+"\nX\n")
		if file != out+"\n" {
			t.Errorf("output file = %q, want %q", file, out)
		}
		if len(r.progress) != 0 || len(r.unshown) == 0 {
			t.Errorf("progress = %q, shown = %q", r.progress, r.unshown)
		}
	}
}

// A tool result far beyond the scanner limit must not block the agent.
func TestLiveRunSurvivesHugeEvents(t *testing.T) {
	r, file, _ := runFakeClaude(t, `cat > /dev/null
echo '{"type":"system","subtype":"init"}'
printf '{"type":"user","message":{"content":"'
head -c 5000000 /dev/zero | tr '\0' x
echo '"}}'
echo '{"type":"result","subtype":"success","result":"done"}'
`)
	if file != "done\n" || len(r.done) != 1 || r.done[0].ExitCode != 0 {
		t.Errorf("file = %q, done = %+v", file, r.done)
	}
	if !reflect.DeepEqual(r.unshown, []string{"done"}) {
		t.Errorf("answer not seen before must be printed: %q", r.unshown)
	}
}

// The Curator parses stdout itself and has no screen.
func TestRunCaptureKeepsPlainOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in is Unix only")
	}
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := RunCapture(context.Background(), config.AgentConfig{Cmd: bin, Args: []string{"--print", "{prompt}"}, PromptInput: config.PromptInputStdin}, "p")
	if err != nil || res.Stdout != "--print\n" {
		t.Errorf("stdout = %q, err = %v", res.Stdout, err)
	}
}
