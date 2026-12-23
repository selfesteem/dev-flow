package agent

import (
	"bytes"
	"context"
	"os/exec"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/model"
)

// P2-1 local pre-verification gate — a first-pass syntax/static-analysis/
// test check with the local toolchain within seconds, before the expensive
// Verifier LLM call. It uses no global Active state, PTY, or
// programInstance (the RunCapture pattern — independent of pipeline
// executions).

// The result types are defined in internal/model for tea.Msg delivery and
// exposed here as aliases (avoids a model → agent import cycle).
type PreVerifyCommandResult = model.PreVerifyCommandResult
type PreVerifyResult = model.PreVerifyResult

// RunPreVerify runs cfg.Commands in order and collects the results. Each
// command runs via 'sh -c' with a per-command timeout (process-group kill
// + WaitDelay). StopOnFirstFailure stops at the first failure.
func RunPreVerify(ctx context.Context, cfg config.PreVerifyConfig) PreVerifyResult {
	res := PreVerifyResult{}
	for _, command := range cfg.Commands {
		if err := ctx.Err(); err != nil {
			break // parent context cancelled — return only the results already run
		}
		cr := runPreVerifyCommand(ctx, command, cfg.TimeoutSeconds)
		res.Commands = append(res.Commands, cr)
		if cr.ExitCode != 0 && cfg.StopOnFirstFailure {
			break
		}
	}
	return res
}

// runPreVerifyCommand runs a single pre-verification command.
func runPreVerifyCommand(parent context.Context, command string, timeoutSeconds int) PreVerifyCommandResult {
	start := time.Now()
	ctx, cancel := context.WithTimeout(parent, time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Env = ChildEnv(nil)
	setProcessGroup(cmd)
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			killProcessGroup(cmd.Process.Pid)
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 3 * time.Second // keeps Wait from hanging when a grandchild holds the pipes

	var combined bytes.Buffer
	cmd.Stdout, cmd.Stderr = &combined, &combined

	runErr := cmd.Run()
	cr := PreVerifyCommandResult{
		Command:  command,
		ExitCode: 0,
		Output:   ansiAll.ReplaceAllString(combined.String(), ""),
		Duration: time.Since(start),
	}
	if ctxErr := ctx.Err(); ctxErr == context.DeadlineExceeded {
		cr.TimedOut = true
		cr.ExitCode = -1
		return cr
	}
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			cr.ExitCode = ee.ExitCode()
		} else {
			cr.ExitCode = -1
		}
	}
	return cr
}
