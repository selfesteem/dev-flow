package agent

import (
	"bufio"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/selfesteem/dev-flow/internal/i18n"
)

// Live progress for Claude Code. `claude --print` prints only the final
// answer, so the screen stays silent for the whole run. For runs shown on
// screen the adapter asks for the event stream instead (claudeLiveArgs), and
// claudeStream turns it back into two things: short progress lines for the
// screen, and the same final answer text mode would have printed — the only
// part that plan files, verdicts and usage-limit detection may see.

// claudeLiveFlags are added to a Claude Code command that did not choose its
// own output format. stream-json requires --verbose in print mode; partial
// messages are what keeps a long answer from looking like silence.
var claudeLiveFlags = []string{"--output-format", "stream-json", "--verbose", "--include-partial-messages"}

const (
	// claudeEventMax caps one event line. Tool results carry whole files, so
	// lines are far longer than bufio.Scanner's limit here; a longer one is
	// skipped, never left unread (that would block the agent on a full pipe).
	claudeEventMax = 32 * 1024 * 1024
	// liveDetailMax caps the path/command part of a progress line (runes).
	liveDetailMax = 160
)

// claudeLiveArgs returns args with the live-output flags inserted. ok is false
// when the command is left alone: not Claude Code by name, not print mode, or
// the user already picked an output format or a schema.
func claudeLiveArgs(cmd string, args []string) (live []string, ok bool) {
	switch strings.ToLower(filepath.Base(cmd)) {
	case "claude", "claude.exe", "claude.cmd":
	default:
		return nil, false
	}
	at, verbose := -1, false
	for i, a := range args {
		name, _, _ := strings.Cut(a, "=")
		switch name {
		case "-p", "--print":
			if at < 0 {
				at = i
			}
		case "--verbose":
			verbose = true
		case "--output-format", "--input-format", "--json-schema":
			return nil, false
		}
	}
	if at < 0 {
		return nil, false
	}
	live = append(live, args[:at]...)
	for _, f := range claudeLiveFlags {
		if f == "--verbose" && verbose {
			continue
		}
		live = append(live, f)
	}
	return append(live, args[at:]...), true
}

// claudeFlagsRejected reports whether the output of a failed run says the
// live-output flags are not understood (an older Claude Code or a wrapper).
func claudeFlagsRejected(lines []string) bool {
	for _, l := range lines {
		l = strings.ToLower(l)
		for _, m := range []string{"unknown option", "unknown argument", "unrecognized", "output-format", "stream-json", "--verbose", "include-partial-messages"} {
			if strings.Contains(l, m) {
				return true
			}
		}
	}
	return false
}

// streamLine is one line the engine publishes.
type streamLine struct {
	Text     string
	Progress bool // screen and log only — never part of the agent's answer
	Shown    bool // part of the answer, but already on screen as progress
}

// claudeStream decodes the event lines of one run.
type claudeStream struct {
	started  bool     // an event has been decoded
	cwd      string   // the agent's working directory, for shorter paths
	lastText string   // last text of the main conversation put on screen
	answers  []string // result texts, in order
	plain    []string // raw lines that are not events
}

type claudeEvent struct {
	Type            string `json:"type"`
	Subtype         string `json:"subtype"`
	Cwd             string `json:"cwd"`
	ParentToolUseID string `json:"parent_tool_use_id"`
	Message         struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Result     *string         `json:"result"`
	Errors     []string        `json:"errors"`
	Attempt    int             `json:"attempt"`
	MaxRetries int             `json:"max_retries"`
	Error      json.RawMessage `json:"error"`
}

type claudeBlock struct {
	Type  string                 `json:"type"`
	Text  string                 `json:"text"`
	Name  string                 `json:"name"`
	Input map[string]interface{} `json:"input"`
}

// feed decodes one stdout line. An event may produce no line at all; unknown
// event types are ignored. A line that is not an event is passed through.
func (s *claudeStream) feed(raw string) []streamLine {
	var head struct {
		Type string `json:"type"`
	}
	text := strings.TrimSpace(raw)
	isObject := strings.HasPrefix(text, "{")
	if isObject && json.Unmarshal([]byte(text), &head) == nil && s.isEvent(head.Type) {
		s.started = true
		var ev claudeEvent
		// A known type with an unexpected shape still yields what did parse.
		_ = json.Unmarshal([]byte(text), &ev)
		ev.Type = head.Type
		return s.event(ev)
	}
	if s.started && isObject {
		// A damaged event: show that something came, but keep it away from the
		// answer — half an event could contain a verdict.
		return []streamLine{{Text: i18n.T("live.unreadable", clip(sanitizeLive(text))), Progress: true}}
	}
	s.plain = append(s.plain, raw)
	return []streamLine{{Text: stripHarmfulAnsi(raw)}}
}

// isEvent tells an event from ordinary JSON output (a wrapper that ignores the
// flags may print the plan itself, which can have a "type" key of its own).
func (s *claudeStream) isEvent(typ string) bool {
	if s.started {
		return typ != ""
	}
	switch typ {
	case "system", "assistant", "user", "result", "stream_event", "rate_limit_event":
		return true
	}
	return false
}

func (s *claudeStream) event(ev claudeEvent) []streamLine {
	switch ev.Type {
	case "system":
		switch ev.Subtype {
		case "init":
			s.cwd = ev.Cwd
		case "api_retry":
			var reason string
			_ = json.Unmarshal(ev.Error, &reason)
			return []streamLine{{Text: i18n.T("live.retry", ev.Attempt, ev.MaxRetries, clip(sanitizeLive(reason))), Progress: true}}
		}
	case "assistant":
		return s.assistant(ev)
	case "result":
		return s.result(ev)
	}
	return nil
}

func (s *claudeStream) assistant(ev claudeEvent) []streamLine {
	var blocks []claudeBlock
	if json.Unmarshal(ev.Message.Content, &blocks) != nil {
		return nil
	}
	sub := ev.ParentToolUseID != ""
	var out []streamLine
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if sub || strings.TrimSpace(b.Text) == "" {
				continue
			}
			s.lastText = b.Text
			for _, l := range strings.Split(sanitizeLive(b.Text), "\n") {
				if strings.TrimSpace(l) != "" {
					out = append(out, streamLine{Text: l, Progress: true})
				}
			}
		case "tool_use":
			line := s.toolLine(b)
			if sub {
				line = "  ↳ " + line
			} else {
				line = "  " + line
			}
			out = append(out, streamLine{Text: line, Progress: true})
		}
	}
	return out
}

// result restores what text mode prints: the result text, or "Error: …" when
// the run ended without one.
func (s *claudeStream) result(ev claudeEvent) []streamLine {
	var answer string
	switch {
	case ev.Result != nil:
		answer = *ev.Result
	case len(ev.Errors) > 0:
		answer = "Error: " + strings.Join(ev.Errors, "; ")
	default:
		answer = "Error: " + ev.Subtype
	}
	s.answers = append(s.answers, answer)
	shown := strings.TrimSpace(answer) == strings.TrimSpace(s.lastText)
	var out []streamLine
	for _, l := range strings.Split(answer, "\n") {
		out = append(out, streamLine{Text: stripHarmfulAnsi(l), Shown: shown})
	}
	return out
}

// fileLines is the content of the output file ('| tee {file}'): the answers,
// or the plain output when the command never spoke the event format.
func (s *claudeStream) fileLines() []string {
	if len(s.answers) == 0 {
		return s.plain
	}
	return strings.Split(strings.Join(s.answers, "\n"), "\n")
}

func (s *claudeStream) toolLine(b claudeBlock) string {
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := b.Input[k].(string); ok && strings.TrimSpace(v) != "" {
				return v
			}
		}
		return ""
	}
	path := func(p string) string { return clip(oneLine(sanitizeLive(s.relative(p)))) }
	switch b.Name {
	case "Read":
		return i18n.T("live.read", path(str("file_path")))
	case "Edit", "MultiEdit", "NotebookEdit":
		return i18n.T("live.edit", path(str("file_path", "notebook_path")))
	case "Write":
		return i18n.T("live.write", path(str("file_path")))
	case "Bash", "PowerShell":
		return i18n.T("live.run", clip(oneLine(sanitizeLive(str("command")))))
	case "Grep", "Glob":
		detail := clip(oneLine(sanitizeLive(str("pattern"))))
		if p := str("path"); p != "" {
			detail += " (" + path(p) + ")"
		}
		return i18n.T("live.search", detail)
	case "WebFetch", "WebSearch":
		return i18n.T("live.web", clip(oneLine(sanitizeLive(str("url", "query")))))
	case "Task", "Agent":
		return i18n.T("live.agent", clip(oneLine(sanitizeLive(str("description", "subagent_type")))))
	}
	return strings.TrimRight(i18n.T("live.tool", clip(oneLine(sanitizeLive(b.Name))),
		clip(oneLine(sanitizeLive(str("description", "subject", "skill", "query", "file_path"))))), " ")
}

// relative shortens a path inside the agent's working directory.
func (s *claudeStream) relative(p string) string {
	if s.cwd == "" || !filepath.IsAbs(p) {
		return p
	}
	rel, err := filepath.Rel(s.cwd, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return p
	}
	return rel
}

// sanitizeLive removes terminal control sequences. Decoded JSON strings can
// hold escape bytes that the line-level ANSI filter never saw.
func sanitizeLive(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, stripAllAnsi(text))
}

// oneLine keeps the first non-empty line and marks that more followed.
func oneLine(text string) string {
	first, rest, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if strings.TrimSpace(rest) != "" {
		return strings.TrimSpace(first) + " …"
	}
	return strings.TrimSpace(first)
}

func clip(text string) string {
	r := []rune(text)
	if len(r) <= liveDetailMax {
		return text
	}
	return string(r[:liveDetailMax]) + "…"
}

// readLongLines calls fn for every line of r until EOF. A line longer than max
// is reported as skipped and its content dropped.
func readLongLines(r io.Reader, max int, fn func(line string, skipped bool)) {
	br := bufio.NewReaderSize(r, 64*1024)
	var buf []byte
	skipped := false
	for {
		part, isPrefix, err := br.ReadLine()
		if err != nil {
			return
		}
		if !skipped && len(buf)+len(part) > max {
			skipped, buf = true, nil
		}
		if !skipped {
			buf = append(buf, part...)
		}
		if isPrefix {
			continue
		}
		fn(string(buf), skipped)
		buf, skipped = buf[:0], false
	}
}
