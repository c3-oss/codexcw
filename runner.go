package codexcw

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultEventBuffer = 1024
	defaultStderrLimit = 1 << 20
	defaultScanMax     = 64 << 20
)

var runCounter atomic.Uint64

// Agent identifies the CLI wrapped by a Runner.
type Agent string

const (
	// AgentCodex wraps codex exec --json.
	AgentCodex Agent = "codex"

	// AgentClaude wraps claude -p --output-format stream-json.
	AgentClaude Agent = "claude"

	// AgentGrok wraps grok --output-format streaming-messages-json.
	AgentGrok Agent = "grok"
)

// Runner starts agent CLI processes and decodes their JSONL event streams.
type Runner struct {
	agent           Agent
	executable      string
	env             []string
	eventBuffer     int
	stderrLimit     int
	scanMaxBytes    int
	defaultSandbox  SandboxMode
	defaultApproval ApprovalPolicy
	now             func() time.Time
}

// Option configures a Runner.
type Option func(*Runner)

// WithAgent selects the wrapped agent CLI. The default is AgentCodex.
func WithAgent(agent Agent) Option {
	return func(r *Runner) {
		if agent != "" {
			r.agent = agent
		}
	}
}

// WithExecutable changes the agent executable path. It is the primary test seam.
func WithExecutable(path string) Option {
	return func(r *Runner) {
		if path != "" {
			r.executable = path
		}
	}
}

// WithEnv appends environment variables to every child process.
func WithEnv(env ...string) Option {
	return func(r *Runner) {
		r.env = append(r.env, env...)
	}
}

// WithEventBuffer changes the per-session event channel buffer.
func WithEventBuffer(n int) Option {
	return func(r *Runner) {
		if n > 0 {
			r.eventBuffer = n
		}
	}
}

// WithStderrLimit changes the captured stderr tail size in bytes.
func WithStderrLimit(n int) Option {
	return func(r *Runner) {
		if n > 0 {
			r.stderrLimit = n
		}
	}
}

// WithScanMaxBytes changes the maximum accepted JSONL line length.
func WithScanMaxBytes(n int) Option {
	return func(r *Runner) {
		if n > 0 {
			r.scanMaxBytes = n
		}
	}
}

// WithDefaultSandbox changes the default sandbox mode.
func WithDefaultSandbox(mode SandboxMode) Option {
	return func(r *Runner) {
		if mode != "" {
			r.defaultSandbox = mode
		}
	}
}

// WithDefaultApproval changes the default approval policy.
func WithDefaultApproval(policy ApprovalPolicy) Option {
	return func(r *Runner) {
		if policy != "" {
			r.defaultApproval = policy
		}
	}
}

// New creates a Runner with safe automation defaults.
func New(opts ...Option) *Runner {
	r := &Runner{
		agent:           AgentCodex,
		eventBuffer:     defaultEventBuffer,
		stderrLimit:     defaultStderrLimit,
		scanMaxBytes:    defaultScanMax,
		defaultSandbox:  SandboxReadOnly,
		defaultApproval: ApprovalNever,
		now:             time.Now,
	}
	for _, opt := range opts {
		opt(r)
	}
	if r.executable == "" {
		r.executable = string(r.agent)
	}
	return r
}

// Handler receives decoded events as they stream from the selected agent.
type Handler interface {
	// HandleCodexEvent processes one decoded agent event.
	HandleCodexEvent(context.Context, Event) error
}

// HandlerFunc adapts a function to Handler.
type HandlerFunc func(context.Context, Event) error

// HandleCodexEvent implements Handler.
func (f HandlerFunc) HandleCodexEvent(ctx context.Context, event Event) error {
	return f(ctx, event)
}

type runConfig struct {
	handler Handler
}

// RunOption configures one run.
type RunOption func(*runConfig)

// WithHandler registers an event handler. A handler error cancels the process.
func WithHandler(handler Handler) RunOption {
	return func(c *runConfig) {
		c.handler = handler
	}
}

// Result summarizes a completed agent invocation.
type Result struct {
	// StructuredOutput holds the structured result reported by the agent.
	StructuredOutput json.RawMessage
	// InvocationUsage reports usage attributable to this invocation when available.
	InvocationUsage *Usage
	// SessionUsage reports cumulative session usage when reported.
	SessionUsage *Usage
	// RunID is the wrapper-assigned run id.
	RunID string

	// ThreadID is the selected agent's session or thread id once known.
	ThreadID string

	// FinalMessage is the last completed agent_message text.
	FinalMessage string

	// Usage contains legacy counters from the last terminal turn event.
	Usage Usage

	// Events contains every decoded event retained by Wait.
	Events []Event

	// Stderr is the captured stderr tail.
	Stderr string

	// StartedAt is the local time when collection started.
	StartedAt time.Time

	// FinishedAt is the local time when the process finished.
	FinishedAt time.Time
}

type sessionOutcome struct {
	result *Result
	err    error
}

// Session represents one running agent process.
type Session struct {
	// ID is the wrapper-assigned run id.
	ID string

	events chan Event
	cancel context.CancelFunc
	done   chan sessionOutcome

	mu       sync.Mutex
	threadID string
	waited   bool
	outcome  sessionOutcome
}

// Events streams decoded events until the process exits.
func (s *Session) Events() <-chan Event {
	return s.events
}

// ThreadID returns the selected agent's id once thread.started has arrived.
func (s *Session) ThreadID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.threadID
}

// Cancel stops the child process through the run context.
func (s *Session) Cancel() error {
	s.cancel()
	return nil
}

// Wait waits for the process to exit and returns the final result.
func (s *Session) Wait() (*Result, error) {
	s.mu.Lock()
	if s.waited {
		outcome := s.outcome
		s.mu.Unlock()
		return outcome.result, outcome.err
	}
	s.mu.Unlock()

	outcome := <-s.done

	s.mu.Lock()
	s.waited = true
	s.outcome = outcome
	s.mu.Unlock()

	return outcome.result, outcome.err
}

// Start launches one agent process and returns immediately.
func (r *Runner) Start(ctx context.Context, req Request, opts ...RunOption) (*Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	cfg := runConfig{}
	for _, opt := range opts {
		opt(&cfg)
	}

	args, stdin, cleanup, err := r.prepare(req)
	if err != nil {
		return nil, err
	}
	if cleanup != nil {
		defer func() {
			if err != nil {
				cleanup()
			}
		}()
	}

	runCtx, cancel := context.WithCancel(ctx)
	// #nosec G204 -- launching the configured agent executable is the wrapper boundary.
	cmd := exec.CommandContext(runCtx, r.executable, args...)
	cmd.Stdin = stdin
	cmd.Env = append(os.Environ(), append(r.env, req.Env...)...)
	// The claude CLI has no --cd flag; the working directory carries the request dir.
	if r.agent == AgentClaude && req.Dir != "" {
		cmd.Dir = req.Dir
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stderrTail := newTailBuffer(r.stderrLimit)
	cmd.Stderr = stderrTail
	cmd.WaitDelay = time.Second

	runID := newRunID()
	session := &Session{
		ID:     runID,
		events: make(chan Event, r.eventBuffer),
		cancel: cancel,
		done:   make(chan sessionOutcome, 1),
	}

	if err = cmd.Start(); err != nil {
		cancel()
		if cleanup != nil {
			cleanup()
		}
		return nil, err
	}

	go r.collect(runCtx, session, cmd, stdout, stderrTail, cleanup, cfg.handler, req.ResumeID != "" || req.ResumeLast || req.ForkID != "")

	return session, nil
}

// eventDecoder turns one JSONL line into zero or more decoded events.
type eventDecoder interface {
	decode(line []byte, runID, threadID string, now time.Time) ([]Event, error)
}

type codexEventDecoder struct{}

func (codexEventDecoder) decode(line []byte, runID, threadID string, now time.Time) ([]Event, error) {
	event, err := decodeEvent(line, runID, threadID, now)
	if err != nil {
		return nil, err
	}
	return []Event{event}, nil
}

func (r *Runner) newEventDecoder() eventDecoder {
	switch r.agent {
	case AgentClaude:
		return newClaudeEventDecoder()
	case AgentGrok:
		return newGrokEventDecoder()
	default:
		return codexEventDecoder{}
	}
}

// Run starts one process, drains its event stream, and waits for completion.
func (r *Runner) Run(ctx context.Context, req Request, opts ...RunOption) (*Result, error) {
	session, err := r.Start(ctx, req, opts...)
	if err != nil {
		return nil, err
	}
	for range session.Events() {
	}
	return session.Wait()
}

func (r *Runner) collect(
	ctx context.Context,
	session *Session,
	cmd *exec.Cmd,
	stdout io.Reader,
	stderrTail *tailBuffer,
	cleanup func(),
	handler Handler,
	resumed bool,
) {
	startedAt := r.now()
	var (
		events                        []Event
		lastEvent                     *Event
		invocationUsage, sessionUsage *Usage
		structuredOutput              json.RawMessage
		finalMessage                  string
		hasFinalAnswer                bool
		usage                         Usage
		threadID                      string
		runErr                        error
	)

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), r.scanMaxBytes)

	decoder := r.newEventDecoder()
	line := 0
scan:
	for scanner.Scan() {
		line++
		raw := bytes.TrimSpace(scanner.Bytes())
		if len(raw) == 0 {
			continue
		}
		decoded, err := decoder.decode(raw, session.ID, threadID, r.now())
		if err != nil {
			runErr = &DecodeError{Line: line, Raw: append([]byte(nil), raw...), Err: err}
			session.cancel()
			break
		}
		for _, event := range decoded {
			if event.ThreadStarted != nil {
				threadID = event.ThreadStarted.ThreadID
				event.ThreadID = threadID
				session.setThreadID(threadID)
			}
			if event.ThreadID == "" {
				event.ThreadID = threadID
			}
			if event.ItemCompleted != nil && event.ItemCompleted.Item.Type == ItemAgentMessage && event.ParentToolUseID == "" {
				item := event.ItemCompleted.Item
				if item.Phase == "final_answer" || !hasFinalAnswer {
					finalMessage = item.Text
					hasFinalAnswer = item.Phase == "final_answer"
				}
			}
			if event.TurnCompleted != nil {
				usage = event.TurnCompleted.Usage
			}
			if event.TurnFailed != nil {
				usage = event.TurnFailed.Usage
			}

			if event.TurnCompleted != nil || event.TurnFailed != nil {
				if event.InvocationUsage == nil && !resumed && event.SessionUsage != nil {
					snapshot := *event.SessionUsage
					snapshot.ModelUsage = maps.Clone(snapshot.ModelUsage)
					event.InvocationUsage = &snapshot
				}
				if event.InvocationUsage != nil {
					invocationUsage = event.InvocationUsage
				}
				if event.SessionUsage != nil {
					sessionUsage = event.SessionUsage
				}
				if event.StructuredOutput != nil {
					structuredOutput = event.StructuredOutput
				}
			}

			eventCopy := event
			lastEvent = &eventCopy
			events = append(events, event)

			select {
			case session.events <- event:
			case <-ctx.Done():
				runErr = ctx.Err()
				session.cancel()
			}
			if runErr != nil {
				break scan
			}

			if handler != nil {
				if err := handler.HandleCodexEvent(ctx, event); err != nil {
					runErr = &HandlerError{Err: err}
					session.cancel()
					break scan
				}
			}
		}
	}

	if err := scanner.Err(); err != nil && runErr == nil {
		runErr = &DecodeError{Line: line + 1, Err: err}
		session.cancel()
	}

	waitErr := cmd.Wait()
	if cleanup != nil {
		cleanup()
	}

	finishedAt := r.now()
	result := &Result{
		RunID:           session.ID,
		ThreadID:        threadID,
		InvocationUsage: invocationUsage, SessionUsage: sessionUsage, StructuredOutput: structuredOutput,
		FinalMessage: finalMessage,
		Usage:        usage,
		Events:       events,
		Stderr:       stderrTail.String(),
		StartedAt:    startedAt,
		FinishedAt:   finishedAt,
	}

	if runErr == nil {
		runErr = classifyAgentEvent(r.agent, lastEvent)
	}
	if runErr == nil {
		runErr = classifyProcessError(ctx, waitErr, result.Stderr, lastEvent)
	}

	close(session.events)
	session.done <- sessionOutcome{result: result, err: runErr}
}

func (s *Session) setThreadID(threadID string) {
	s.mu.Lock()
	s.threadID = threadID
	s.mu.Unlock()
}

func classifyProcessError(ctx context.Context, waitErr error, stderr string, lastEvent *Event) error {
	if waitErr == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}

	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		return &ExitError{
			Code:      exitErr.ExitCode(),
			Stderr:    stderr,
			LastEvent: lastEvent,
			Err:       waitErr,
		}
	}
	return waitErr
}

func classifyAgentEvent(agent Agent, lastEvent *Event) error {
	if lastEvent == nil {
		return nil
	}
	if lastEvent.Error != nil || lastEvent.TurnFailed != nil {
		switch agent {
		case AgentClaude:
			return &ClaudeError{Event: *lastEvent}
		case AgentGrok:
			return &GrokError{Event: *lastEvent}
		default:
			return &CodexError{Event: *lastEvent}
		}
	}
	return nil
}

func newRunID() string {
	return fmt.Sprintf("run-%d-%d", time.Now().UnixNano(), runCounter.Add(1))
}

func (r *Runner) prepare(req Request) (_ []string, _ io.Reader, cleanup func(), err error) {
	switch r.agent {
	case AgentClaude:
		return r.prepareClaude(req)
	case AgentGrok:
		return r.prepareGrok(req)
	case AgentCodex:
	default:
		return nil, nil, nil, fmt.Errorf("%w: unknown agent: %s", ErrInvalidRequest, r.agent)
	}
	if err := validateRequest(req); err != nil {
		return nil, nil, nil, err
	}

	schemaPath := req.OutputSchemaPath
	if len(req.OutputSchema) > 0 {
		file, err := os.CreateTemp("", "codexcw-schema-*.json")
		if err != nil {
			return nil, nil, nil, err
		}
		schemaPath = file.Name()
		cleanup = func() {
			_ = os.Remove(file.Name())
		}
		if _, err := file.Write(req.OutputSchema); err != nil {
			_ = file.Close()
			cleanup()
			return nil, nil, nil, err
		}
		if err := file.Close(); err != nil {
			cleanup()
			return nil, nil, nil, err
		}
	}

	args := []string{"exec"}
	if req.ResumeID != "" || req.ResumeLast {
		args = append(args, "resume")
	} else if req.ForkID != "" {
		args = append(args, "fork")
	}

	args = r.appendCommonArgs(args, req, schemaPath)

	if req.ResumeLast {
		args = append(args, "--last")
	}
	if req.ResumeAll {
		args = append(args, "--all")
	}

	if req.ResumeID != "" {
		args = append(args, req.ResumeID)
	} else if req.ForkID != "" {
		args = append(args, req.ForkID)
	}
	args = append(args, "-")

	return args, promptReader(req), cleanup, nil
}

func validateRequest(req Request) error {
	if req.Prompt == "" && req.Stdin == nil {
		return ErrPromptRequired
	}
	if req.PermissionMode != "" || len(req.AllowedTools) > 0 || len(req.DisallowedTools) > 0 {
		return fmt.Errorf("%w: permission mode and tool filters require the claude agent", ErrInvalidRequest)
	}
	if len(req.OutputSchema) > 0 && req.OutputSchemaPath != "" {
		return fmt.Errorf("%w: output schema path and inline schema are mutually exclusive", ErrInvalidRequest)
	}
	resume := req.ResumeID != "" || req.ResumeLast
	if req.ResumeID != "" && req.ResumeLast {
		return fmt.Errorf("%w: resume id and resume last are mutually exclusive", ErrInvalidRequest)
	}
	if req.IncludePartialMessages {
		return fmt.Errorf("%w: partial messages are not supported by codex", ErrInvalidRequest)
	}
	if req.ForkID != "" && (resume || req.ResumeAll) {
		return fmt.Errorf("%w: fork and resume are mutually exclusive", ErrInvalidRequest)
	}
	if req.ResumeAll && !resume {
		return fmt.Errorf("%w: resume all requires resume id or resume last", ErrInvalidRequest)
	}
	if resume || req.ForkID != "" {
		if req.Dir != "" || len(req.AddDirs) > 0 || req.Profile != "" {
			return fmt.Errorf("%w: dir, add dirs, and profile are not supported by codex exec resume or fork", ErrInvalidRequest)
		}
	}
	switch req.CyberAccessProgram {
	case "", CyberAccessStandard, CyberAccessDaybreakBlue, CyberAccessDaybreakRed:
	default:
		return fmt.Errorf("%w: unknown cyber access program: %s", ErrInvalidRequest, req.CyberAccessProgram)
	}
	return nil
}

func (r *Runner) appendCommonArgs(args []string, req Request, schemaPath string) []string {
	continuation := req.ResumeID != "" || req.ResumeLast || req.ForkID != ""

	args = append(args, "--json")
	if !continuation {
		args = append(args, "--color", "never")
	}
	if req.StrictConfig {
		args = append(args, "--strict-config")
	}
	if req.Model != "" {
		args = append(args, "-m", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+tomlString(req.Effort))
	}
	if req.Profile != "" && !continuation {
		args = append(args, "-p", req.Profile)
	}
	for _, feature := range req.Enable {
		args = append(args, "--enable", feature)
	}
	for _, feature := range req.Disable {
		args = append(args, "--disable", feature)
	}
	for _, image := range req.Images {
		args = append(args, "-i", image)
	}
	if !req.RequireGitRepo {
		args = append(args, "--skip-git-repo-check")
	}
	if !req.Persistent {
		args = append(args, "--ephemeral")
	}
	if req.IgnoreUserConfig {
		args = append(args, "--ignore-user-config")
	}
	if req.IgnoreRules {
		args = append(args, "--ignore-rules")
	}
	if req.CyberAccessProgram != "" {
		args = append(args, "--cyber-access-program", string(req.CyberAccessProgram))
	}
	if req.DangerouslyBypassSandbox {
		args = append(args, "--dangerously-bypass-approvals-and-sandbox")
	} else {
		sandbox := req.Sandbox
		if sandbox == "" {
			sandbox = r.defaultSandbox
		}
		if continuation {
			args = append(args, "-c", fmt.Sprintf("sandbox_mode=%q", string(sandbox)))
		} else {
			args = append(args, "--sandbox", string(sandbox))
		}
		approval := req.Approval
		if approval == "" {
			approval = r.defaultApproval
		}
		args = append(args, "-c", fmt.Sprintf("approval_policy=%q", string(approval)))
	}
	if req.DangerouslyBypassHooks {
		args = append(args, "--dangerously-bypass-hook-trust")
	}
	if !continuation {
		if req.Dir != "" {
			args = append(args, "-C", req.Dir)
		}
		for _, dir := range req.AddDirs {
			args = append(args, "--add-dir", dir)
		}
	}
	if schemaPath != "" {
		args = append(args, "--output-schema", schemaPath)
	}
	if req.OutputLastMessagePath != "" {
		args = append(args, "-o", req.OutputLastMessagePath)
	}
	for _, override := range req.Config {
		args = append(args, "-c", override.String())
	}
	return args
}

func tomlString(value string) string {
	// JSON string escapes are valid in TOML. TOML also requires escaping DEL.
	encoded, _ := json.Marshal(value)
	return strings.ReplaceAll(string(encoded), "\x7f", `\u007f`)
}

func promptReader(req Request) io.Reader {
	switch {
	case req.Prompt != "" && req.Stdin != nil:
		return io.MultiReader(
			strings.NewReader(req.Prompt),
			strings.NewReader("\n\n<stdin>\n"),
			req.Stdin,
			strings.NewReader("\n</stdin>\n"),
		)
	case req.Prompt != "":
		return strings.NewReader(req.Prompt)
	default:
		return req.Stdin
	}
}

type tailBuffer struct {
	mu    sync.Mutex
	limit int
	data  []byte
}

func newTailBuffer(limit int) *tailBuffer {
	return &tailBuffer{limit: limit}
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.limit <= 0 {
		return len(p), nil
	}
	b.data = append(b.data, p...)
	if len(b.data) > b.limit {
		b.data = append([]byte(nil), b.data[len(b.data)-b.limit:]...)
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}
