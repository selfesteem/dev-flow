package workflow

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// Stage4 domain model (brief 3.5) — separates the user's work unit (Task),
// logical steps (Step), and CLI execution units (Execution). Status strings
// are serialized into the session JSON (.dev-flow-state.json v2) and are
// covered by value-fixing tests.

// TaskStatus is the lifecycle state of a task.
type TaskStatus string

const (
	TaskActive    TaskStatus = "ACTIVE"
	TaskCompleted TaskStatus = "COMPLETED"
	TaskFailed    TaskStatus = "FAILED"
	TaskAborted   TaskStatus = "ABORTED"
)

// StepKind is the kind of a logical step. git maps to the
// ConfirmCommit/ConfirmPush stages (Pre-flight Ruling 5).
type StepKind string

const (
	StepArchitect StepKind = "architect"
	StepHITL      StepKind = "hitl"
	StepBuilder   StepKind = "builder"
	StepVerifier  StepKind = "verifier"
	StepGit       StepKind = "git"
)

// StepStatus is the progress state of a step.
type StepStatus string

const (
	StepPending     StepStatus = "PENDING"
	StepRunning     StepStatus = "RUNNING"
	StepInterrupted StepStatus = "INTERRUPTED"
	StepPassed      StepStatus = "PASSED"
	StepFailed      StepStatus = "FAILED"
	StepSkipped     StepStatus = "SKIPPED"
)

// Task is one requirement pipeline submitted by the user.
type Task struct {
	ID          string     `json:"id"`
	Requirement string     `json:"requirement"`
	CreatedAt   time.Time  `json:"createdAt"`
	Status      TaskStatus `json:"status"`
}

// Step is a logical step. A retry reuses the same Step and only increments
// Attempts (the counting unit of RetryPolicy.MaxAttemptsPerStep).
type Step struct {
	ID       string     `json:"id"`
	TaskID   string     `json:"taskId"`
	Kind     StepKind   `json:"kind"`
	Status   StepStatus `json:"status"`
	Attempts int        `json:"attempts"`
	// Approved is the HITL approval record. It grounds the conditional
	// Builder-crash retry (behavior_change_1) and must stay recordable in
	// the missing-history scenario (session resume) too.
	Approved bool `json:"approved,omitempty"`
}

// Execution is a CLI execution unit. The output body is split off into a
// log file and only metadata is stored in the session (brief risk
// mitigation).
type Execution struct {
	ID     string `json:"id"`
	StepID string `json:"stepId"`
	TaskID string `json:"taskId"`
	Agent  string `json:"agent"`
	// Cmd is the CLI command actually executed (fallback switching
	// included). Per-role usage aggregation uses it to pick the collector.
	Cmd       string    `json:"cmd,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt,omitempty"`
	ExitCode  int       `json:"exitCode,omitempty"`
	Signal    string    `json:"signal,omitempty"`
	LogFile   string    `json:"logFile,omitempty"`
}

// ID generation rules (brief T1): task_{unix}_{rand4},
// step_{kind}_{seq}, exec_{unix}_{rand4}. Deterministic formatters are
// separated from random tokens to keep them testable.
func NewTaskID(unix int64, rand4 string) string { return fmt.Sprintf("task_%d_%s", unix, rand4) }
func NewStepID(kind StepKind, seq int) string   { return fmt.Sprintf("step_%s_%d", kind, seq) }
func NewExecID(unix int64, rand4 string) string { return fmt.Sprintf("exec_%d_%s", unix, rand4) }

// RandToken generates a 4-hex-digit token (ID suffix).
func RandToken() string {
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		return "0000" // keep the format rule even on entropy failure
	}
	return hex.EncodeToString(b)
}

// HistorySnapshot returns a deep copy of the history — so the lazy-saving
// goroutine never shares the Engine's underlying slices (lesson I1:
// snapshots copy at call time).
func (e *Engine) HistorySnapshot() ([]Task, []Step, []Execution) {
	tasks := make([]Task, len(e.Tasks))
	copy(tasks, e.Tasks)
	steps := make([]Step, len(e.Steps))
	copy(steps, e.Steps)
	execs := make([]Execution, len(e.Executions))
	copy(execs, e.Executions)
	return tasks, steps, execs
}

// StartTask starts a new task and resets the previous task's step and
// execution history. Submitting a new requirement after a pipeline
// completes is the origin of the new history.
func (e *Engine) StartTask(requirement string) Task {
	tsk := Task{
		ID:          NewTaskID(time.Now().Unix(), RandToken()),
		Requirement: requirement,
		CreatedAt:   time.Now(),
		Status:      TaskActive,
	}
	e.Tasks = append(e.Tasks, tsk)
	e.Steps = nil
	e.Executions = nil
	e.BaseRequirement = requirement
	e.LastLogPath = ""
	e.AttemptHistory = nil
	e.pendingIssues = nil
	e.lastFailureFP = ""
	e.identicalFailures = 0
	return tsk
}

// CompleteTask records the terminal status of the current task.
func (e *Engine) CompleteTask(status TaskStatus) {
	if len(e.Tasks) == 0 {
		return
	}
	e.Tasks[len(e.Tasks)-1].Status = status
}

func (e *Engine) activeTaskID() string {
	if len(e.Tasks) == 0 {
		return ""
	}
	return e.Tasks[len(e.Tasks)-1].ID
}

// StepByKind returns a copy of the current Step of the given kind.
func (e *Engine) StepByKind(kind StepKind) (Step, bool) {
	for _, s := range e.Steps {
		if s.Kind == kind {
			return s, true
		}
	}
	return Step{}, false
}

// BeginStep starts a logical step. An existing Step is reused (retry
// semantics); otherwise a new one is created. Attempts is not incremented
// here — RecordExecution increments it per actual execution.
func (e *Engine) BeginStep(kind StepKind) Step {
	for i := range e.Steps {
		if e.Steps[i].Kind == kind {
			e.Steps[i].Status = StepRunning
			return e.Steps[i]
		}
	}
	seq := 0
	for _, s := range e.Steps {
		if s.Kind == kind {
			seq++
		}
	}
	s := Step{
		ID:     NewStepID(kind, seq+1),
		TaskID: e.activeTaskID(),
		Kind:   kind,
		Status: StepRunning,
	}
	e.Steps = append(e.Steps, s)
	return s
}

// FinishStep records the terminal status of a step. A missing Step is
// ignored (so missing-history scenarios do not break the ruling path).
func (e *Engine) FinishStep(kind StepKind, status StepStatus) {
	for i := range e.Steps {
		if e.Steps[i].Kind == kind {
			e.Steps[i].Status = status
			return
		}
	}
}

// ApproveStep leaves an approval record. A missing Step is created so the
// record exists — approvals after a session resume (v1, no history) also
// ground a Builder retry.
func (e *Engine) ApproveStep(kind StepKind) {
	for i := range e.Steps {
		if e.Steps[i].Kind == kind {
			e.Steps[i].Approved = true
			return
		}
	}
	e.Steps = append(e.Steps, Step{
		ID:       NewStepID(kind, 1),
		TaskID:   e.activeTaskID(),
		Kind:     kind,
		Status:   StepPending,
		Approved: true,
	})
}

// RecordExecution records a CLI execution and increments the step's
// Attempts. EndedAt/ExitCode/Signal/LogFile are filled in by the caller
// when the execution finishes.
func (e *Engine) RecordExecution(kind StepKind, agent string, startedAt time.Time) Execution {
	s := e.BeginStep(kind)
	ex := Execution{
		ID:        NewExecID(time.Now().Unix(), RandToken()),
		StepID:    s.ID,
		TaskID:    s.TaskID,
		Agent:     agent,
		StartedAt: startedAt,
	}
	e.Executions = append(e.Executions, ex)
	for i := range e.Steps {
		if e.Steps[i].Kind == kind {
			e.Steps[i].Attempts++
		}
	}
	return ex
}

// LastExecution returns a copy of the most recent Execution of the step.
// Used by retry feedback to attach "only the latest execution result"
// (behavior_change_2).
func (e *Engine) LastExecution(kind StepKind) (Execution, bool) {
	s, ok := e.StepByKind(kind)
	if !ok {
		return Execution{}, false
	}
	for i := len(e.Executions) - 1; i >= 0; i-- {
		if e.Executions[i].StepID == s.ID {
			return e.Executions[i], true
		}
	}
	return Execution{}, false
}

// SetExecutionCmd records the actual CLI command on an execution (for
// usage aggregation).
func (e *Engine) SetExecutionCmd(execID, cmd string) {
	for i := range e.Executions {
		if e.Executions[i].ID == execID {
			e.Executions[i].Cmd = cmd
			return
		}
	}
}

// FinishExecution applies the completion info to the most recent record
// (matching the caller's snapshot).
func (e *Engine) FinishExecution(execID string, endedAt time.Time, exitCode int, signal string, logFile string) {
	for i := range e.Executions {
		if e.Executions[i].ID == execID {
			e.Executions[i].EndedAt = endedAt
			e.Executions[i].ExitCode = exitCode
			e.Executions[i].Signal = signal
			e.Executions[i].LogFile = logFile
			return
		}
	}
}
