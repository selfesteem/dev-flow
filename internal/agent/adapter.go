package agent

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

// RunRequest is an agent execution request (brief 3.7 adapter
// standardization).
type RunRequest struct {
	Prompt   string
	Filename string
	AgentKey string // invocation key: architect/builder/verifier and so on
	// Live asks for progress while the agent runs. Only runs shown on screen
	// set it; background captures (RunCapture) keep the plain output.
	Live bool
}

// CommandSpec is the complete specification of an execution command.
// Execute builds the process from this spec alone — the boundary between
// config interpretation (adapter) and execution (engine).
type CommandSpec struct {
	Cmd      string
	Args     []string
	UsePty   bool
	UseShell bool // when true, the form Cmd="sh", Args=["-c", script]
	Env      []string
	// OutputFile is the engine-direct recording path that replaces the
	// '| tee {file}' wrapping (P0-1). When non-empty, the raw stdout
	// (before ANSI removal) is written to this path — unlike a shell
	// pipe, the agent's failing exit code is preserved.
	OutputFile string
	// OutputAppend is whether to append to an existing file (the tee -a
	// variant).
	OutputAppend bool
	// StdinData is the data injected on standard input as the prompt
	// (P0-2, promptInput=stdin).
	StdinData []byte
	// TempFiles is the list of temporary files the engine deletes after
	// the execution (P0-2).
	TempFiles []string
	// Notice is a one-line hint for the user (e.g. the automatic
	// large-prompt fallback).
	Notice string
	// ClaudeStream marks stdout as Claude Code's event stream
	// (claudestream.go) instead of plain text.
	ClaudeStream bool
	// PlainArgs is Args without the live-output flags, used to run again
	// when the command does not understand them.
	PlainArgs []string
}

// AgentAdapter is the adapter contract that turns a config into a
// CommandSpec.
type AgentAdapter interface {
	Name() string
	BuildCommand(cfg config.AgentConfig, req RunRequest) (CommandSpec, error)
}

// GenericAdapter is the default adapter. It handles the {prompt}/
// {filename} substitution and pipes in the config. The '| tee {filename}'
// wrapping is converted to engine-direct recording (OutputFile) to
// preserve the exit code (P0-1); other pipes run via sh -c + pipefail.
type GenericAdapter struct{}

// DefaultAdapter is the adapter currently in use.
var DefaultAdapter AgentAdapter = GenericAdapter{}

// LargePromptThreshold is the prompt size (bytes) beyond which arg mode
// automatically falls back to a temporary file. 32KiB leaves a safe margin
// under Linux MAX_ARG_STRLEN (128KiB per string) (P0-2).
const LargePromptThreshold = 32 * 1024

func (GenericAdapter) Name() string { return "generic" }

// extractTeeRedirect cuts the trailing ['|','tee',X] (or
// ['|','tee','-a',X]) tokens off args when they match exactly and returns
// the file path.
func extractTeeRedirect(args []string) (remaining []string, outputFile string, appendMode bool) {
	n := len(args)
	if n >= 3 && args[n-3] == "|" && args[n-2] == "tee" && args[n-1] != "" {
		return args[:n-3], args[n-1], false
	}
	if n >= 4 && args[n-4] == "|" && args[n-3] == "tee" &&
		(args[n-2] == "-a" || args[n-2] == "--append") && args[n-1] != "" {
		return args[:n-4], args[n-1], true
	}
	return args, "", false
}

// argsHavePipe reports whether any argument contains '|'.
func argsHavePipe(args []string) bool {
	for _, a := range args {
		if strings.Contains(a, "|") {
			return true
		}
	}
	return false
}

// resolvePromptInput normalizes the configured value (empty = "arg") into
// the actual delivery mode, and in arg mode auto-falls back to file
// delivery when the prompt exceeds the threshold (P0-2). When promptViaFile
// is true, the {prompt_file} placeholder already delivers the prompt via a
// file, so no automatic fallback happens (avoids creating a second
// temporary file).
func resolvePromptInput(cfgPromptInput, prompt string, promptViaFile bool) (mode string, autoFallback bool) {
	switch cfgPromptInput {
	case config.PromptInputStdin:
		return config.PromptInputStdin, false
	case config.PromptInputFile:
		return config.PromptInputFile, false
	default: // "", "arg", and unknown values leniently mean arg
		if !promptViaFile && len(prompt) > LargePromptThreshold {
			return config.PromptInputFile, true
		}
		return config.PromptInputArg, false
	}
}

// createPromptFile writes the prompt to a temporary file (0600) and returns
// its path plus a reference phrase. The caller (the engine) deletes the
// file after the execution.
func createPromptFile(prompt string) (path, refText string, err error) {
	f, err := os.CreateTemp("", "dev-flow-prompt-*.txt")
	if err != nil {
		return "", "", err
	}
	name := f.Name()
	if _, err := f.Write([]byte(prompt)); err != nil {
		f.Close()
		os.Remove(name)
		return "", "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", "", err
	}
	return name, fmt.Sprintf("다음 파일의 지시를 끝까지 읽고 그대로 수행하라: %s", name), nil
}

// BuildCommand picks one of two paths based on whether any pipe remains
// after removing the tee wrapping.
func (GenericAdapter) BuildCommand(cfg config.AgentConfig, req RunRequest) (CommandSpec, error) {
	args := make([]string, len(cfg.Args))
	for i, arg := range cfg.Args {
		arg = strings.ReplaceAll(arg, "{filename}", req.Filename)
		args[i] = arg
	}

	// Strip the '| tee {file}' wrapping (P0-1) — the engine records the
	// file directly.
	args, outputFile, appendMode := extractTeeRedirect(args)

	// promptText is the expression substituted for {prompt} (arg = the
	// original text, file = the file reference phrase).
	promptText := req.Prompt
	var tempFiles []string

	// {prompt_file} placeholder: whatever the mode, create a temporary
	// file and substitute its path. The prompt is now delivered via file,
	// so the arg-mode automatic fallback is suppressed too.
	promptViaFile := argsHavePlaceholder(args, "{prompt_file}")
	if promptViaFile {
		path, _, err := createPromptFile(req.Prompt)
		if err != nil {
			return failBuild(tempFiles, err)
		}
		tempFiles = append(tempFiles, path)
		for i := range args {
			args[i] = strings.ReplaceAll(args[i], "{prompt_file}", path)
		}
	}

	mode, autoFallback := resolvePromptInput(cfg.PromptInput, req.Prompt, promptViaFile)

	spec := CommandSpec{
		UsePty:       cfg.UsePty,
		OutputFile:   outputFile,
		OutputAppend: appendMode,
	}
	if autoFallback {
		spec.Notice = fmt.Sprintf("⚠️ 프롬프트 %dKB — 임시 파일로 전달", (len(req.Prompt)+1023)/1024)
	}

	switch mode {
	case config.PromptInputFile:
		path, ref, err := createPromptFile(req.Prompt)
		if err != nil {
			return failBuild(tempFiles, err)
		}
		tempFiles = append(tempFiles, path)
		promptText = ref
	case config.PromptInputStdin:
		spec.StdinData = []byte(req.Prompt)
	}

	if !argsHavePipe(args) {
		// Direct execution path: pass the prompt as a raw argument (no
		// shell escaping needed)
		withPrompt := func(args []string) []string {
			if mode == config.PromptInputStdin {
				return removeStandalonePromptArgs(args)
			}
			out := make([]string, len(args))
			for i, arg := range args {
				arg = strings.ReplaceAll(arg, `"{prompt}"`, promptText)
				out[i] = strings.ReplaceAll(arg, "{prompt}", promptText)
			}
			return out
		}
		spec.Cmd = cfg.Cmd
		spec.Args = withPrompt(args)
		// Live events need a pipe: a PTY would mix stderr into them. Print mode
		// does not need a terminal, and a Builder switched to claude by hand
		// inherits usePty from the default Builder. stdin with a PTY is still
		// rejected below.
		if req.Live && (!spec.UsePty || spec.StdinData == nil) {
			if live, ok := claudeLiveArgs(cfg.Cmd, args); ok {
				spec.UsePty = false
				spec.PlainArgs = spec.Args
				spec.Args = withPrompt(live)
				spec.ClaudeStream = true
			}
		}
		spec.TempFiles = tempFiles
		if err := rejectStdinWithPty(spec); err != nil {
			return failBuild(tempFiles, err)
		}
		return spec, nil
	}

	// Shell execution path: deliver the prompt via an environment variable
	// to avoid newline/special-character issues. pipefail is added so a
	// failing command earlier in the pipeline is reflected in the exit
	// code (sh implementations without pipefail silently ignore it via
	// 2>/dev/null).
	if mode == config.PromptInputStdin {
		// stdin mode: remove/blank the arguments that were substituted as
		// "$DEV_FLOW_PROMPT".
		args = removeStandalonePromptArgs(args)
		for i, arg := range args {
			if strings.Contains(arg, "{prompt}") {
				args[i] = strings.ReplaceAll(strings.ReplaceAll(arg, `"{prompt}"`, ""), "{prompt}", "")
			}
		}
	} else {
		for i, arg := range args {
			arg = strings.ReplaceAll(arg, `"{prompt}"`, `"$DEV_FLOW_PROMPT"`)
			arg = strings.ReplaceAll(arg, "{prompt}", `"$DEV_FLOW_PROMPT"`)
			args[i] = arg
		}
		spec.Env = []string{"DEV_FLOW_PROMPT=" + promptText}
	}
	cmdStr := fmt.Sprintf("%s %s", cfg.Cmd, strings.Join(args, " "))
	spec.Cmd = "sh"
	spec.Args = []string{"-c", "set -o pipefail 2>/dev/null; " + cmdStr}
	spec.UseShell = true
	spec.TempFiles = tempFiles
	if err := rejectStdinWithPty(spec); err != nil {
		return failBuild(tempFiles, err)
	}
	return spec, nil
}

// argsHavePlaceholder reports whether any argument contains the
// placeholder.
func argsHavePlaceholder(args []string, placeholder string) bool {
	for _, a := range args {
		if strings.Contains(a, placeholder) {
			return true
		}
	}
	return false
}

// removeStandalonePromptArgs removes arguments that are exactly {prompt}
// (or "{prompt}") and blanks the placeholder in arguments mixed with other
// text (promptInput=stdin — claude --print reads stdin when no prompt
// argument is given).
func removeStandalonePromptArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		switch arg {
		case "{prompt}", `"{prompt}"`:
			continue // drop standalone arguments
		}
		if strings.Contains(arg, "{prompt}") {
			arg = strings.ReplaceAll(strings.ReplaceAll(arg, `"{prompt}"`, ""), "{prompt}", "")
		}
		out = append(out, arg)
	}
	return out
}

// rejectStdinWithPty rejects the stdin+PTY combination — there is no
// reliable way to inject data into a PTY, so failing early on this inert
// combination is the safe move.
func rejectStdinWithPty(spec CommandSpec) error {
	if spec.StdinData != nil && spec.UsePty {
		return fmt.Errorf("promptInput=stdin은 usePty=false에서만 지원합니다")
	}
	return nil
}

// failBuild cleans up the temporary files already created on a build
// failure and wraps the error.
func failBuild(tempFiles []string, err error) (CommandSpec, error) {
	for _, f := range tempFiles {
		os.Remove(f)
	}
	return CommandSpec{}, fmt.Errorf("failed to build command: %w", err)
}

// AgentResult is the outcome of an agent execution. Exit code, signal,
// output, and duration are preserved so higher layers (the Stage4 history
// model and so on) can use them.
type AgentResult struct {
	ExitCode    int
	Signal      string // "signal" when killed by a signal (the exact name is a non-goal — keep portability)
	StdoutLines []string
	StderrLines []string
	Duration    time.Duration
	// liveRejected is set when the command refused the live-output flags
	// before doing anything; the engine then runs it again without them.
	liveRejected bool
}
