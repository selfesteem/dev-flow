// Package agent runs external CLI agents: the execution engine with
// adapters and command specs, plan schema validation, and parsing of the
// Verifier's structured verdict.
package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/creack/pty"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/model"
)

// activeProcessInfo is the process-tracking info for the running agent.
// It carries pid+start time instead of a bare *os.Process to reduce
// PID-reuse misjudgment.
type activeProcessInfo struct {
	process      *os.Process
	pid          int       // process group leader (child) PID
	startedAt    time.Time // start time — guards against PID reuse
	useGroupKill bool      // whether a new process group was created on Unix (group kill possible)
}

var activeProcess *activeProcessInfo
var activeMutex sync.Mutex
var programInstance *tea.Program
var activeAgentCmd string
var activeCancel context.CancelFunc

func SetProgram(p *tea.Program) {
	programInstance = p
}

// ActivePid returns the PID of the currently running agent process (0
// when there is none).
func ActivePid() int {
	activeMutex.Lock()
	defer activeMutex.Unlock()
	if activeProcess != nil {
		return activeProcess.pid
	}
	return 0
}

// ActiveStatus returns the PID and aliveness of the currently running
// agent. (0, false) when nothing is tracked. Used for the progress
// heartbeat display.
func ActiveStatus() (pid int, alive bool) {
	pid = ActivePid()
	if pid == 0 {
		return 0, false
	}
	return pid, processAlive(pid)
}

// ActiveCmd returns the base name of the actually executed command of the
// last agent started ("" when there is none). Used for session records
// (LastAgent) and /proc cmdline matching — a logical name (verifier and
// the like) differs from the real binary name and cannot be matched.
func ActiveCmd() string {
	activeMutex.Lock()
	defer activeMutex.Unlock()
	return activeAgentCmd
}

// KillActiveProcess terminates the running agent and cancels the execution
// context. On Unix it kills the whole process group (SIGTERM → up to 2s
// wait → SIGKILL) so grandchild processes of the sh -c path cannot
// survive, and falls back to the legacy process.Kill() where a group kill
// is impossible.
func KillActiveProcess() {
	activeMutex.Lock()
	info := activeProcess
	cancel := activeCancel
	activeProcess = nil
	activeCancel = nil
	activeMutex.Unlock()

	if cancel != nil {
		cancel() // cancel the context → triggers ptmx.Close and other cleanup paths
	}
	if info == nil {
		return
	}
	if info.useGroupKill && processGroupAlive(info.pid) {
		killProcessGroup(info.pid)
		return
	}
	if info.process != nil {
		info.process.Kill()
	}
}

// setActive records the process-tracking info of a running process.
func setActive(info *activeProcessInfo, cancel context.CancelFunc, cmdName string) {
	activeMutex.Lock()
	defer activeMutex.Unlock()
	activeProcess = info
	activeCancel = cancel
	activeAgentCmd = cmdName
}

// clearActive releases the tracking info when the execution ends (only if
// this run still owns it).
func clearActive(info *activeProcessInfo) {
	activeMutex.Lock()
	defer activeMutex.Unlock()
	if activeProcess == info {
		activeProcess = nil
		activeCancel = nil
		activeAgentCmd = ""
	}
}

func stripHarmfulAnsi(str string) string {
	result := str

	replacer := strings.NewReplacer(
		"\x1b[0m", "",
		"\x1b[1m", "",
		"\x1b[2m", "",
		"\x1b[3m", "",
		"\x1b[4m", "",
		"\x1b[7m", "",
		"\x1b[22m", "",
		"\x1b[23m", "",
		"\x1b[24m", "",
		"\x1b[27m", "",
		"\x1b[30m", "",
		"\x1b[31m", "",
		"\x1b[32m", "",
		"\x1b[33m", "",
		"\x1b[34m", "",
		"\x1b[35m", "",
		"\x1b[36m", "",
		"\x1b[37m", "",
		"\x1b[39m", "",
		"\x1b[90m", "",
		"\x1b[91m", "",
		"\x1b[92m", "",
		"\x1b[93m", "",
		"\x1b[94m", "",
		"\x1b[95m", "",
		"\x1b[96m", "",
		"\x1b[97m", "",
		"\x1b[38;5;22m", "",
		"\x1b[38;5;28m", "",
		"\x1b[38;5;34m", "",
		"\x1b[38;5;35m", "",
		"\x1b[38;5;40m", "",
		"\x1b[38;5;49m", "",
		"\x1b[38;5;81m", "",
		"\x1b[38;5;82m", "",
		"\x1b[38;5;114m", "",
		"\x1b[38;5;115m", "",
		"\x1b[38;5;119m", "",
		"\x1b[38;5;120m", "",
		"\x1b[38;5;154m", "",
		"\x1b[38;5;155m", "",
		"\x1b[38;5;159m", "",
		"\x1b[38;5;185m", "",
		"\x1b[38;5;186m", "",
		"\x1b[38;5;187m", "",
		"\x1b[38;5;191m", "",
		"\x1b[38;5;208m", "",
		"\x1b[38;5;209m", "",
		"\x1b[38;5;214m", "",
		"\x1b[38;5;215m", "",
		"\x1b[38;5;220m", "",
		"\x1b[38;5;221m", "",
		"\x1b[38;5;222m", "",
		"\x1b[38;5;226m", "",
		"\x1b[38;5;227m", "",
		"\x1b[38;5;228m", "",
		"\x1b[38;5;229m", "",
		"\x1b[48;5;52m", "",
		"\x1b[48;5;88m", "",
		"\x1b[48;5;94m", "",
		"\x1b[48;5;100m", "",
		"\x1b[48;5;124m", "",
		"\x1b[48;5;160m", "",
		"\x1b[48;5;196m", "",
		"\x1b[48;5;202m", "",
		"\x1b[48;5;208m", "",
		"\x1b[48;5;214m", "",
		"\x1b[48;5;226m", "",
		"\x1b[48;5;232m", "",
		"\x1b[48;5;233m", "",
		"\x1b[48;5;234m", "",
		"\x1b[48;5;235m", "",
		"\x1b[48;5;236m", "",
		"\x1b[48;5;237m", "",
		"\x1b[48;5;238m", "",
		"\x1b[48;5;239m", "",
		"\x1b[48;5;240m", "",
		"\x1b[48;5;241m", "",
		"\x1b[48;5;242m", "",
		"\x1b[48;5;243m", "",
		"\x1b[48;5;244m", "",
		"\x1b[48;5;245m", "",
		"\x1b[48;5;246m", "",
		"\x1b[48;5;247m", "",
		"\x1b[48;5;248m", "",
		"\x1b[48;5;249m", "",
		"\x1b[48;5;250m", "",
		"\x1b[48;5;251m", "",
		"\x1b[48;5;252m", "",
		"\x1b[48;5;253m", "",
		"\x1b[48;5;254m", "",
		"\x1b[48;5;255m", "",
		"\x1b[?25h", "",
		"\x1b[?25l", "",
		"\x1b[?1000h", "",
		"\x1b[?1000l", "",
		"\x1b[?1002h", "",
		"\x1b[?1002l", "",
		"\x1b[?1003h", "",
		"\x1b[?1003l", "",
		"\x1b[?1006h", "",
		"\x1b[?1006l", "",
	)

	result = replacer.Replace(result)
	result = strings.ReplaceAll(result, "\r", "")

	return result
}

func stripAllAnsi(str string) string {
	ansiPattern := regexp.MustCompile(`\x1b\[([0-9;]*[a-zA-Z]|\?[0-9;]*[a-zA-Z])|\x1b[()][0-9A-Z]|\x1b.`)
	result := ansiPattern.ReplaceAllString(str, "")

	result = strings.ReplaceAll(result, "\r", "")

	return result
}

// openOutputWriter opens the file the engine writes directly (replacing
// tee, P0-1).
func openOutputWriter(path string, appendMode bool) (*os.File, *bufio.Writer, error) {
	flags := os.O_WRONLY | os.O_CREATE
	if appendMode {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return nil, nil, err
	}
	return f, bufio.NewWriter(f), nil
}

func runAgentWithPty(ctx context.Context, cancel context.CancelFunc, cmd *exec.Cmd, spec CommandSpec, cmdName string, agentName string, sinks ...LineSink) AgentResult {
	start := time.Now()
	// Open the output file (if any) before starting the PTY — failures
	// surface immediately as execution failures.
	var (
		outFile *os.File
		outBuf  *bufio.Writer
	)
	if spec.OutputFile != "" {
		f, w, err := openOutputWriter(spec.OutputFile, spec.OutputAppend)
		if err != nil {
			cancel()
			if programInstance != nil {
				programInstance.Send(model.AgentDoneMsg{
					ExitCode: -1,
					ErrorLog: fmt.Sprintf("failed to open output file: %v", err),
					Agent:    agentName,
					Notice:   spec.Notice,
				})
			}
			return AgentResult{ExitCode: -1, Duration: time.Since(start)}
		}
		outFile, outBuf = f, w
	}
	// Note: pty.Start sets SysProcAttr (Setsid+Setctty). setsid makes the
	// child the leader of a new session (pgid == pid), so process-group
	// kills keep working. Do not add Setpgid — it triggers fork/exec EPERM.
	ptmx, err := pty.Start(cmd)
	if err != nil {
		if outFile != nil {
			outFile.Close()
		}
		if programInstance != nil {
			programInstance.Send(model.AgentDoneMsg{
				ExitCode: -1,
				ErrorLog: fmt.Sprintf("failed to start PTY: %v", err),
				Agent:    agentName,
				Notice:   spec.Notice,
			})
		}
		return AgentResult{ExitCode: -1, Duration: time.Since(start)}
	}
	defer ptmx.Close()

	pty.Setsize(ptmx, &pty.Winsize{Rows: 50, Cols: 220})

	info := &activeProcessInfo{
		process:      cmd.Process,
		pid:          cmd.Process.Pid,
		startedAt:    time.Now(),
		useGroupKill: true,
	}
	setActive(info, cancel, cmdName)

	// Context cancel → ptmx.Close (scanner-loop cleanup) → process-group
	// kill.
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			ptmx.Close()
			KillActiveProcess()
		case <-done:
		}
	}()

	scanner := bufio.NewScanner(ptmx)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var outLines []string
	var fileWriteErr error
	for scanner.Scan() {
		raw := scanner.Text()
		line := stripAllAnsi(raw)
		// Record the raw (ANSI included) and screen-clean lines separately
		// (Stage4 execution log).
		emitLine(sinks, raw, line)
		// The output file records the raw line. Note that a PTY mixes
		// stderr into stdout, so the file can be mixed too (inherent PTY
		// behavior).
		if outBuf != nil && fileWriteErr == nil {
			if _, werr := outBuf.WriteString(raw + "\n"); werr != nil {
				fileWriteErr = werr
			}
		}
		if line != "" {
			outLines = append(outLines, line)
			if programInstance != nil {
				programInstance.Send(model.AgentOutputMsg{
					Line:     line,
					IsStderr: false,
					Agent:    agentName,
				})
			}
		}
	}

	if outBuf != nil {
		if err := outBuf.Flush(); err != nil && fileWriteErr == nil {
			fileWriteErr = err
		}
		_ = outFile.Close()
	}

	err = cmd.Wait()
	close(done)

	exitCode := 0
	signal := ""
	if err != nil {
		if pathErr, ok := err.(*os.PathError); ok && pathErr.Err == io.EOF {
			exitCode = 0
		} else if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
			if exitCode == -1 {
				signal = "signal" // killed by a signal (preserve cancel/force-kill info)
			}
		} else {
			exitCode = 1
		}
	}

	result := AgentResult{
		ExitCode:    exitCode,
		Signal:      signal,
		StdoutLines: outLines,
		Duration:    time.Since(start),
	}

	if programInstance != nil {
		programInstance.Send(model.AgentDoneMsg{
			ExitCode: exitCode,
			ErrorLog: fileWriteErrMsg(fileWriteErr),
			Agent:    agentName,
			Notice:   spec.Notice,
		})
	}

	clearActive(info)

	return result
}

// fileWriteErrMsg converts an output-file write error into one ErrorLog
// line ("" when nil).
func fileWriteErrMsg(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("output file write failed: %v", err)
}

// RunAgent is a compatibility wrapper using context.Background() (for the
// gradual transition).
func RunAgent(cfg config.AgentConfig, prompt string, filename string, agentName string) tea.Cmd {
	return RunAgentContext(context.Background(), cfg, prompt, filename, agentName)
}

// RunAgentContext runs an agent with a cancellable context. Config
// interpretation belongs to DefaultAdapter (GenericAdapter) and execution
// to the Execute family (adapter/engine split — brief 3.7). Context
// cancellation connects to an actual child-process kill (process-group
// wide).
func RunAgentContext(parent context.Context, cfg config.AgentConfig, prompt string, filename string, agentName string, sinks ...LineSink) tea.Cmd {
	return func() tea.Msg {
		spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{
			Prompt:   prompt,
			Filename: filename,
			AgentKey: agentName,
			Live:     true,
		})
		if err != nil {
			if programInstance != nil {
				programInstance.Send(model.AgentDoneMsg{
					ExitCode: -1,
					ErrorLog: fmt.Sprintf("failed to build command: %v", err),
					Agent:    agentName,
					Notice:   spec.Notice,
				})
			}
			return nil
		}
		// The actually executed command (base name) — for session records
		// and liveness-verification matching (Stage2 I3). spec.Cmd is "sh"
		// on the shell path, so derive it from cfg.Cmd.
		return ExecuteContext(parent, spec, filepath.Base(cfg.Cmd), agentName, sinks...)()
	}
}

// Execute is the common execution engine that runs an agent from a
// CommandSpec alone. Cancelling ctx connects to an actual child-process
// kill (process-group wide).
func Execute(ctx context.Context, spec CommandSpec, agentName string, sinks ...LineSink) tea.Cmd {
	return ExecuteContext(ctx, spec, filepath.Base(spec.Cmd), agentName, sinks...)
}

// ExecuteContext is the internal form of Execute with an explicit cmdName.
// RunAgentContext uses it because even on the shell path it must record
// the cfg.Cmd base name in the session. StdinData is injected on standard
// input (P0-2); TempFiles are cleaned up after the execution ends.
func ExecuteContext(ctx context.Context, spec CommandSpec, cmdName string, agentName string, sinks ...LineSink) tea.Cmd {
	return func() tea.Msg {
		runCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer removeTempFiles(spec.TempFiles)

		newCmd := func() *exec.Cmd {
			cmd := exec.CommandContext(runCtx, spec.Cmd, spec.Args...)
			cmd.Env = ChildEnv(spec.Env)
			if spec.StdinData != nil {
				cmd.Stdin = bytes.NewReader(spec.StdinData)
			}
			return cmd
		}

		if spec.UsePty {
			runAgentWithPty(runCtx, cancel, newCmd(), spec, cmdName, agentName, sinks...)
			return nil
		}
		res := runAgentDirect(runCtx, cancel, newCmd(), spec, cmdName, agentName, sinks...)
		if res.liveRejected {
			publishLine(sinks, agentName, streamLine{Text: i18n.T("live.unsupported"), Progress: true})
			spec.Args, spec.PlainArgs, spec.ClaudeStream = spec.PlainArgs, nil, false
			runAgentDirect(runCtx, cancel, newCmd(), spec, cmdName, agentName, sinks...)
		}
		return nil
	}
}

// publishLine sends one decoded line to the logs and the screen.
func publishLine(sinks []LineSink, agentName string, l streamLine) {
	if !l.Shown {
		emitLine(sinks, l.Text, l.Text)
	}
	if l.Text != "" && programInstance != nil {
		programInstance.Send(model.AgentOutputMsg{
			Line:     l.Text,
			Agent:    agentName,
			Progress: l.Progress,
			Shown:    l.Shown,
		})
	}
}

// activityInterval limits how often events without a visible line are
// reported (a long answer arrives as thousands of them).
const activityInterval = time.Second

// readClaudeStream consumes the event stream until EOF and returns the lines
// of the agent's answer (the counterpart of plain stdout lines).
func readClaudeStream(r io.Reader, stream *claudeStream, agentName string, sinks []LineSink) []string {
	var answer []string
	var lastActivity time.Time
	readLongLines(r, claudeEventMax, func(raw string, skipped bool) {
		var lines []streamLine
		if !skipped {
			lines = stream.feed(raw)
		}
		for _, l := range lines {
			publishLine(sinks, agentName, l)
			if !l.Progress && l.Text != "" {
				answer = append(answer, l.Text)
			}
		}
		if len(lines) == 0 && programInstance != nil && time.Since(lastActivity) >= activityInterval {
			lastActivity = time.Now()
			programInstance.Send(model.AgentActivityMsg{Agent: agentName})
		}
	})
	return answer
}

// removeTempFiles cleans up temporary prompt files (P0-2). It must also be
// called on build-failure and execution-failure paths so no file is left
// behind.
func removeTempFiles(files []string) {
	for _, f := range files {
		os.Remove(f)
	}
}

// runAgentDirect runs the direct exec path (stdout/stderr pipes) and
// returns the result. The ANSI filter rules (stripHarmfulAnsi) and message
// publishing rules stay as in Stage2. With spec.OutputFile set, the raw
// stdout lines are written to the file (P0-1, replacing tee). With
// spec.ClaudeStream, the file and the answer lines come from the decoded
// events, never from the event JSON.
func runAgentDirect(ctx context.Context, cancel context.CancelFunc, cmd *exec.Cmd, spec CommandSpec, cmdName string, agentName string, sinks ...LineSink) AgentResult {
	start := time.Now()

	// Open the output file before Start — failures surface as execution
	// failures (exit -1).
	var (
		outFile *os.File
		outBuf  *bufio.Writer
	)
	if spec.OutputFile != "" {
		f, w, err := openOutputWriter(spec.OutputFile, spec.OutputAppend)
		if err != nil {
			cancel()
			if programInstance != nil {
				programInstance.Send(model.AgentDoneMsg{
					ExitCode: -1,
					ErrorLog: fmt.Sprintf("failed to open output file: %v", err),
					Agent:    agentName,
					Notice:   spec.Notice,
				})
			}
			return AgentResult{ExitCode: -1, Duration: time.Since(start)}
		}
		outFile, outBuf = f, w
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		if outFile != nil {
			outFile.Close()
		}
		if programInstance != nil {
			programInstance.Send(model.AgentDoneMsg{
				ExitCode: -1,
				ErrorLog: fmt.Sprintf("failed to create stdout pipe: %v", err),
				Agent:    agentName,
				Notice:   spec.Notice,
			})
		}
		return AgentResult{ExitCode: -1, Duration: time.Since(start)}
	}

	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		if outFile != nil {
			outFile.Close()
		}
		if programInstance != nil {
			programInstance.Send(model.AgentDoneMsg{
				ExitCode: -1,
				ErrorLog: fmt.Sprintf("failed to create stderr pipe: %v", err),
				Agent:    agentName,
				Notice:   spec.Notice,
			})
		}
		return AgentResult{ExitCode: -1, Duration: time.Since(start)}
	}

	setProcessGroup(cmd) // SysProcAttr must be set before Start

	if err := cmd.Start(); err != nil {
		cancel()
		if programInstance != nil {
			programInstance.Send(model.AgentDoneMsg{
				ExitCode: -1,
				ErrorLog: fmt.Sprintf("failed to start command: %v", err),
				Agent:    agentName,
				Notice:   spec.Notice,
			})
		}
		return AgentResult{ExitCode: -1, Duration: time.Since(start)}
	}

	info := &activeProcessInfo{
		process:      cmd.Process,
		pid:          cmd.Process.Pid,
		startedAt:    time.Now(),
		useGroupKill: true,
	}
	setActive(info, cancel, cmdName)

	// A watcher goroutine makes the context cancellation actually perform
	// the process-group kill.
	waitDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			KillActiveProcess()
		case <-waitDone:
		}
	}()

	var outLines []string
	var errorLines []string
	var errorMu sync.Mutex
	var fileWriteFailed bool
	var stream claudeStream
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		if spec.ClaudeStream {
			outLines = readClaudeStream(stdout, &stream, agentName, sinks)
			return
		}
		scanner := NewLineScanner(stdout)
		for scanner.Scan() {
			raw := scanner.Text()
			line := stripHarmfulAnsi(raw)
			emitLine(sinks, raw, line) // record raw/clean separately (Stage4)
			// The output file records the raw text before ANSI removal
			// (same as tee). Written sequentially in this goroutine, so
			// there is no race with the scanner.
			if outBuf != nil && !fileWriteFailed {
				if _, werr := outBuf.WriteString(raw + "\n"); werr != nil {
					fileWriteFailed = true
					errorMu.Lock()
					errorLines = append(errorLines, fmt.Sprintf("output file write failed: %v", werr))
					errorMu.Unlock()
				}
			}
			if line != "" {
				outLines = append(outLines, line)
				if programInstance != nil {
					programInstance.Send(model.AgentOutputMsg{
						Line:     line,
						IsStderr: false,
						Agent:    agentName,
					})
				}
			}
		}
	}()

	go func() {
		defer wg.Done()
		scanner := NewLineScanner(stderr)
		for scanner.Scan() {
			raw := scanner.Text()
			line := stripHarmfulAnsi(raw)
			emitLine(sinks, raw, line) // record raw/clean separately (Stage4)
			if line != "" && programInstance != nil {
				programInstance.Send(model.AgentOutputMsg{
					Line:     line,
					IsStderr: true,
					Agent:    agentName,
				})
			}
			errorMu.Lock()
			errorLines = append(errorLines, line)
			errorMu.Unlock()
		}
	}()

	// StdoutPipe/StderrPipe close as soon as cmd.Wait confirms process
	// exit (the pipe race documented on exec.Cmd). If Wait closes the
	// pipes before the scanners read the buffered lines, output is lost
	// (reproducible under race load) — drain both pipes to EOF and only
	// then reap via Wait. If the process closed the pipes but is still
	// running, Wait still waits for exit, so there is no deadlock (on
	// cancel, the watcher goroutine group-kills → drain completes at EOF).
	wg.Wait()

	// File writing is finalized only after every output line is written
	// (Flush → Close).
	if outBuf != nil {
		if spec.ClaudeStream {
			for _, l := range stream.fileLines() {
				// A write error is sticky in bufio and reported by Flush below.
				_, _ = outBuf.WriteString(l + "\n")
			}
		}
		if err := outBuf.Flush(); err != nil {
			errorLines = append(errorLines, fmt.Sprintf("output file flush failed: %v", err))
		}
		if err := outFile.Close(); err != nil {
			errorLines = append(errorLines, fmt.Sprintf("output file close failed: %v", err))
		}
	}

	waitErr := cmd.Wait()
	close(waitDone)

	exitCode := 0
	signal := ""
	if waitErr != nil {
		exitCode = 1
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
			if exitCode == -1 {
				signal = "signal" // killed by a signal (preserve cancel/force-kill info)
			}
		}
	}

	result := AgentResult{
		ExitCode:    exitCode,
		Signal:      signal,
		StdoutLines: outLines,
		StderrLines: errorLines,
		Duration:    time.Since(start),
	}

	if spec.PlainArgs != nil && exitCode > 0 && !stream.started && ctx.Err() == nil &&
		claudeFlagsRejected(append(append([]string{}, errorLines...), stream.plain...)) {
		result.liveRejected = true
		clearActive(info)
		return result // not finished: ExecuteContext runs it again
	}

	if programInstance != nil {
		programInstance.Send(model.AgentDoneMsg{
			ExitCode: exitCode,
			ErrorLog: strings.Join(errorLines, "\n"),
			Agent:    agentName,
			Notice:   spec.Notice,
		})
	}

	clearActive(info)

	return result
}

type LineScanner struct {
	scanner *bufio.Scanner
}

func NewLineScanner(r io.Reader) *LineScanner {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	return &LineScanner{scanner: scanner}
}

func (ls *LineScanner) Scan() bool {
	return ls.scanner.Scan()
}

func (ls *LineScanner) Text() string {
	return ls.scanner.Text()
}

func (ls *LineScanner) Err() error {
	return ls.scanner.Err()
}

func GeneratePlanFilename(requirement string) string {
	timestamp := time.Now().Format("20060102")

	hash := sha256.Sum256([]byte(requirement))
	shortHash := hex.EncodeToString(hash[:])[:7]

	return fmt.Sprintf("%s/AI_PLAN_%s_%s_TEMP.json", config.PlansDir, timestamp, shortHash)
}

func StripMarkdown(text string) string {
	result := text

	result = strings.ReplaceAll(result, "**", "")
	result = strings.ReplaceAll(result, "__", "")
	result = strings.ReplaceAll(result, "*", "")
	result = strings.ReplaceAll(result, "_", "")
	result = strings.ReplaceAll(result, "```", "")
	result = strings.ReplaceAll(result, "`", "")

	re := strings.NewReplacer(
		"###", "##",
		"####", "###",
		"#####", "####",
		"######", "#####",
	)
	result = re.Replace(result)

	return strings.TrimSpace(result)
}

func stripMarkdownCodeBlock(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		idx := strings.Index(s, "\n")
		if idx != -1 {
			s = s[idx+1:]
		}
		if strings.HasSuffix(s, "```") {
			s = s[:strings.LastIndex(s, "```")]
		}
		s = strings.TrimSpace(s)
	}
	return s
}

func extractPlanTitle(content string) string {
	// JSON form: extract from the "title" key
	trimmed := strings.TrimSpace(content)
	trimmed = stripMarkdownCodeBlock(trimmed)

	if strings.HasPrefix(trimmed, "{") {
		var data map[string]interface{}
		if err := json.Unmarshal([]byte(trimmed), &data); err == nil {
			if title, ok := data["title"].(string); ok && title != "" {
				return title
			}
		}
	}

	// Markdown fallback: extract from the # heading
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "##") {
			return StripMarkdown(strings.TrimSpace(strings.TrimPrefix(line, "#")))
		}
	}
	return ""
}
