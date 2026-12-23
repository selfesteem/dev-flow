package agent

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

// CaptureResult is the output of RunCapture. Stdout/Stderr are the raw
// text with all ANSI sequences removed.
type CaptureResult struct {
	Stdout, Stderr string
	ExitCode       int
}

var ansiAll = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)

// RunCapture runs an agent once and returns the whole output (for the
// background Curator). It uses no global Active state, programInstance, or
// PTY, so it is independent of pipeline executions. When ctx is cancelled
// the process group is killed. An abnormal exit code is returned as
// ExitCode, not as an error (only start failure, ctx cancellation, and
// timeout are errors).
func RunCapture(ctx context.Context, cfg config.AgentConfig, prompt string) (CaptureResult, error) {
	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: prompt, AgentKey: "curator"})
	if err != nil {
		return CaptureResult{ExitCode: -1}, err
	}
	defer removeTempFiles(spec.TempFiles)
	cmd := exec.CommandContext(ctx, spec.Cmd, spec.Args...)
	cmd.Env = ChildEnv(spec.Env)
	if spec.StdinData != nil {
		cmd.Stdin = bytes.NewReader(spec.StdinData)
	}
	setProcessGroup(cmd)
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			killProcessGroup(cmd.Process.Pid)
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 3 * time.Second // keeps Wait from hanging when a grandchild holds the pipes
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb

	runErr := cmd.Run()
	// A spec with OutputFile set also leaves the output in the file after
	// the run (consistency handling).
	if spec.OutputFile != "" && runErr == nil {
		if werr := os.WriteFile(spec.OutputFile, out.Bytes(), 0o644); werr != nil {
			return CaptureResult{ExitCode: -1}, fmt.Errorf("failed to open output file: %w", werr)
		}
	}
	res := CaptureResult{
		Stdout: ansiAll.ReplaceAllString(out.String(), ""),
		Stderr: ansiAll.ReplaceAllString(errb.String(), ""),
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		res.ExitCode = -1
		return res, fmt.Errorf("curator 실행 중단: %w", ctxErr)
	}
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
			return res, nil
		}
		res.ExitCode = -1
		return res, runErr
	}
	return res, nil
}
