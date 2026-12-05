# codexcw — Go examples

The Go library lives at the module root: `github.com/c3-oss/codexcw`.

```bash
go get github.com/c3-oss/codexcw
```

Runners drive Codex (the default), Claude Code, or Grok Build; the selected agent's
executable must be on `PATH` and authenticated — `codex` new enough to support
`codex exec --json`, `claude` new enough to support
`--output-format stream-json`, and `grok` new enough to support
`streaming-messages-json`. Codex
defaults are automation-friendly: read-only sandbox, approval `never`,
ephemeral sessions, color off, git-check skipped.

## Two ways to run

Every recipe works in either mode:

- **Blocking** — `runner.Run(ctx, req)` starts the process, drains its events,
  and returns the final `*Result`.
- **Concurrent** — `runner.Start(ctx, req)` returns immediately with a
  `*Session`; consume `session.Events()` from a goroutine and call
  `session.Wait()` for the result. This is the Go-idiomatic "async" form.

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/c3-oss/codexcw"
)

func main() {
	ctx := context.Background()
	runner := codexcw.New()

	// Blocking.
	result, err := runner.Run(ctx, codexcw.Request{Prompt: "diga oi"})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result.FinalMessage)
}
```

```go
// Concurrent: stream events live, then collect the result.
session, err := runner.Start(ctx, codexcw.Request{Prompt: "resuma este repo"})
if err != nil {
	log.Fatal(err)
}

for event := range session.Events() {
	if event.ItemCompleted != nil && event.ItemCompleted.Item.Type == codexcw.ItemAgentMessage {
		fmt.Println(event.ItemCompleted.Item.Text)
	}
}

result, err := session.Wait()
if err != nil {
	log.Fatal(err)
}
fmt.Println("usage:", result.Usage.TotalTokens)
```

The recipes below use `Run` for brevity; swap in the `Start` + goroutine pattern
above to consume events live.

## Per-event callback

A `Handler` runs for every decoded event. Returning an error cancels the run.

```go
result, err := runner.Run(ctx, codexcw.Request{Prompt: "trabalhe"},
	codexcw.WithHandler(codexcw.HandlerFunc(func(ctx context.Context, e codexcw.Event) error {
		switch e.Type {
		case codexcw.EventItemCompleted:
			if e.ItemCompleted.Item.Type == codexcw.ItemCommandExecution {
				fmt.Println("$", e.ItemCompleted.Item.Command)
			}
		case codexcw.EventTurnCompleted:
			fmt.Println("tokens:", e.TurnCompleted.Usage.TotalTokens)
		}
		return nil
	})),
)
_ = result
_ = err
```

```go
// A handler that aborts the run on the first command execution.
var errStop = errors.New("stop")

_, err := runner.Run(ctx, codexcw.Request{Prompt: "..."},
	codexcw.WithHandler(codexcw.HandlerFunc(func(_ context.Context, e codexcw.Event) error {
		if e.Type == codexcw.EventItemStarted && e.ItemStarted.Item.Type == codexcw.ItemCommandExecution {
			return errStop
		}
		return nil
	})),
)

var handlerErr *codexcw.HandlerError
if errors.As(err, &handlerErr) {
	fmt.Println("cancelled by handler:", handlerErr.Err)
}
```

## Resume a session

Codex sessions are resumable by thread id. Run once, capture
`result.ThreadID`, then continue the same thread with `ResumeID`.

```go
first, err := runner.Run(ctx, codexcw.Request{Prompt: "crie um arquivo TODO.md"})
if err != nil {
	log.Fatal(err)
}
threadID := first.ThreadID

second, err := runner.Run(ctx, codexcw.Request{
	Prompt:   "agora adicione 3 itens ao TODO.md",
	ResumeID: threadID,
})
if err != nil {
	log.Fatal(err)
}
fmt.Println(second.FinalMessage)
```

```go
// Resume the most recent thread instead of tracking ids yourself.
_, _ = runner.Run(ctx, codexcw.Request{Prompt: "continue", ResumeLast: true})

// ResumeAll disables Codex's cwd filtering while resuming.
_, _ = runner.Run(ctx, codexcw.Request{Prompt: "continue", ResumeID: threadID, ResumeAll: true})
```

> Resume runs do **not** accept `Dir`, `AddDirs`, or `Profile` — setting them
> returns `ErrInvalidRequest`.

## Sandbox modes

```go
// Read-only is the default. Let Codex write inside the workspace:
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt:  "refatore o pacote foo",
	Sandbox: codexcw.SandboxWorkspaceWrite,
})

// Remove sandbox filesystem restrictions entirely:
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt:  "...",
	Sandbox: codexcw.SandboxDangerFullAccess,
})
```

## Approval policies

```go
// Defaults to ApprovalNever (no prompts). The safer interactive middle ground:
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt:   "...",
	Sandbox:  codexcw.SandboxWorkspaceWrite,
	Approval: codexcw.ApprovalOnRequest,
})
```

`ApprovalUntrusted` is deprecated. Codex 0.167 and newer refuse
`approval_policy="untrusted"` and exit before the run starts (the exit error's
captured stderr holds Codex's "no longer supported" message), so use
`ApprovalOnRequest` or `ApprovalNever` for Codex runs. The value is still passed
through for older Codex releases, and Grok runs still map it to Grok's `default`
permission mode.

## ⚠️ Bypass sandbox and approvals

> **Danger.** `DangerouslyBypassSandbox` runs Codex with
> `--dangerously-bypass-approvals-and-sandbox`: no sandbox, no approval prompts.
> Only use this in a disposable, fully-trusted environment.

```go
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt:                   "...",
	DangerouslyBypassSandbox: true,
})

// Run enabled hooks without persisted trust:
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt:                 "...",
	DangerouslyBypassHooks: true,
})
```

## Run many with bounded concurrency

```go
group, err := runner.RunMany(ctx, []codexcw.Request{
	{Prompt: "review package A"},
	{Prompt: "review package B"},
	{Prompt: "review package C"},
}, codexcw.WithMaxConcurrent(2))
if err != nil {
	log.Fatal(err)
}

// Multiplexed events across all runs.
for ev := range group.Events() {
	fmt.Printf("[%d] %s\n", ev.Index, ev.Event.Type)
}

results, err := group.Wait() // err is *GroupError if any run failed
for _, r := range results {
	if r.Err != nil {
		fmt.Printf("[%d] failed: %v\n", r.Index, r.Err)
		continue
	}
	fmt.Printf("[%d] %s\n", r.Index, r.Result.FinalMessage)
}
_ = err
```

## Config overrides

Each `ConfigOverride` becomes a `-c key=value` argument.

```go
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt: "...",
	Config: []codexcw.ConfigOverride{
		{Key: "model_reasoning_effort", Value: `"high"`},
		{Key: "tools.web_search", Value: "true"},
	},
})
```

## Fast mode (`/fast`)

Codex Fast mode uses the `priority` service tier.

```go
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt: "...",
	Config: []codexcw.ConfigOverride{
		{Key: "service_tier", Value: `"priority"`},
	},
})
```

## Structured output

Ask Codex to conform its final message to a JSON Schema, and write it to a file.

```go
schema := []byte(`{"type":"object","properties":{"summary":{"type":"string"}},"required":["summary"]}`)

result, err := runner.Run(ctx, codexcw.Request{
	Prompt:                "resuma o repo como JSON",
	OutputSchema:          schema, // written to a temp file and passed as --output-schema
	OutputLastMessagePath: "out.json",
})
if err != nil {
	log.Fatal(err)
}
fmt.Println(result.FinalMessage) // conforms to the schema
```

## Working directory and extra dirs

```go
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt:  "...",
	Dir:     "/work/project",
	AddDirs: []string{"/work/shared", "/work/vendor"},
})
```

## Model and profile

```go
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt:  "...",
	Model:   "o3",
	Profile: "work",
})
```

## Reading stream results

Set `IncludePartialMessages` on a Claude or Grok request to receive incremental
content blocks. The completed assistant message still arrives. With a Claude or
Grok output schema, read `StructuredOutput` on the run result for the agent's JSON
value. Use `InvocationUsage` to account for this call and `SessionUsage`
to display cumulative usage when the CLI supplies it. Grok's native
`streaming-json` format can report `reasoning_tokens`. The wrapper uses
`streaming-messages-json` for its message and tool blocks.

For Codex, pass `ForkID` with a prompt to branch from an existing thread.
The result carries the new thread ID. Resume and fork requests inherit prior
usage, so only the session total is available for them.

## Reasoning effort

`Effort` sets the reasoning effort for one run. Codex receives it as
`-c model_reasoning_effort="<level>"` (new runs and resume) and Claude as
`--effort <level>`. The value is passed through unchecked: Codex accepts a
different set of levels per model (`codex debug models` lists each model's
`supported_reasoning_levels`, such as `low` through `max` or `ultra`), and
Claude Code accepts `low`, `medium`, `high`, `xhigh`, and `max`. Grok receives
`--reasoning-effort <level>`. A raw
`model_reasoning_effort` config override is passed after it and wins.

```go
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt: "...",
	Effort: "high",
})
```

## Cyber access program

`CyberAccessProgram` passes `--cyber-access-program` to Codex, on new runs and
on resume. The programs are `CyberAccessStandard`, `CyberAccessDaybreakBlue`,
and `CyberAccessDaybreakRed`; any other value returns `ErrInvalidRequest`
before the process starts. The field is Codex-only: Claude and Grok runners
return `ErrInvalidRequest` when it is set.

Codex marks the option as experimental and honors it only with the OpenAI
provider.

```go
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt:             "...",
	CyberAccessProgram: codexcw.CyberAccessDaybreakBlue,
})
```

An empty `CyberAccessProgram` is the zero value and omits the flag.

The example CLI exposes the same option:
`codexcw run --cyber-access-program daybreak_blue "..."`. The CLI rejects an
explicitly empty `--cyber-access-program=`.

## Claude Code agent

The runner also wraps Claude Code's non-interactive mode
(`claude -p --output-format stream-json`). Select it with `WithAgent`; the
`claude` executable must be on `PATH` and authenticated. Events are normalized
into the same `Event` model — `thread.started` carries the Claude session id,
tool calls become `item.started`/`item.completed` pairs, and the final
`result` maps to `turn.completed` — with `Raw` always keeping the original
Claude JSON line.

```go
runner := codexcw.New(codexcw.WithAgent(codexcw.AgentClaude))

result, err := runner.Run(ctx, codexcw.Request{
	Prompt:         "crie um arquivo TODO.md",
	Model:          codexcw.ClaudeModelHaiku, // "haiku", "sonnet", "opus", or "fable"
	PermissionMode: codexcw.PermissionAcceptEdits,
})
if err != nil {
	log.Fatal(err)
}

fmt.Println("tokens:", result.Usage.TotalTokens)
fmt.Println("cost USD:", result.Usage.TotalCostUSD)
```

```go
// Tool filters, structured output, and resume work per request:
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt:          "rode os testes",
	Model:           codexcw.ClaudeModelSonnet,
	AllowedTools:    []string{"Bash(go test *)", "Read"},
	DisallowedTools: []string{"WebSearch"},
})

first, _ := runner.Run(ctx, codexcw.Request{Prompt: "lembre disto", Persistent: true})
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt:     "continue",
	ResumeID:   first.ThreadID, // or ResumeLast: true
	Persistent: true,
})
```

Claude runs support `Dir` (applied as the process working directory),
`AddDirs`, `Effort` (passed as `--effort`), `OutputSchema`/`OutputSchemaPath`
(passed as `--json-schema`), and `DangerouslyBypassSandbox` (passed as
`--dangerously-skip-permissions`).
`PermissionMode`, `AllowedTools`, and `DisallowedTools` are claude-only;
codex-only fields (`Sandbox`, `Approval`, `Profile`, `Config`, `Images`,
feature flags) return `ErrInvalidRequest` on a claude runner.
The permission modes are `PermissionAcceptEdits`, `PermissionAuto`,
`PermissionBypassPermissions`, `PermissionManual`, `PermissionDontAsk`, and
`PermissionPlan`. Claude usage includes cache creation, total cost, and
per-model details in `Usage.ModelUsage`.

Claude account limits are available through the CLI's `/usage` report:

```go
accountUsage, err := codexcw.GetClaudeAccountUsage(ctx, codexcw.ClaudeAccountUsageRequest{})
if err != nil {
	log.Fatal(err)
}
for _, window := range accountUsage.Windows {
	fmt.Printf("%s: %.1f%% used, resets %s\n",
		window.Label, window.UsedPercent, window.ResetsAt)
}
```

`ClaudeAccountUsage.Raw` preserves the complete JSON result and `Report`
preserves Claude Code's human-readable response.

## Grok Build agent

Select Grok Build with `AgentGrok`. The wrapper invokes `grok` with
`--no-auto-update`, `--output-format streaming-messages-json`, `--verbatim`,
and a temporary `--prompt-file`. The prompt file is removed after the process
exits.

```go
runner := codexcw.New(codexcw.WithAgent(codexcw.AgentGrok))

result, err := runner.Run(ctx, codexcw.Request{
	Prompt:          "revise este repositório",
	Dir:             "/work/project",
	Model:           "grok-code-fast-1",
	Profile:         "reviewer", // passed as --agent
	Sandbox:         codexcw.SandboxWorkspaceWrite,
	AllowedTools:    []string{"Bash(go test *)"},
	DisallowedTools: []string{"WebSearch"},
	OutputSchema:    []byte(`{"type":"object"}`),
})
if err != nil {
	log.Fatal(err)
}
fmt.Println(result.FinalMessage)
```

New Grok runs default to the `read-only` sandbox and `dontAsk` permission
mode. `SandboxWorkspaceWrite` maps to Grok's `workspace` profile and
`SandboxDangerFullAccess` maps to `off`. `ApprovalNever` maps to `dontAsk`;
`ApprovalUntrusted` and `ApprovalOnRequest` map to Grok's `default` mode.
Set `PermissionMode` to choose a Grok permission mode directly; it is mutually
exclusive with `Approval`. `DangerouslyBypassSandbox` selects `--sandbox off`
with `bypassPermissions`.

`ResumeID` and `ResumeLast` map to `--resume` and `--continue`. A resume
request without an explicit `Sandbox` omits the flag so Grok restores the
session's saved sandbox. Grok always persists sessions, so `Persistent` does
not change its invocation. Grok does not expose an account-usage helper.

`Stdin` is folded into the prompt before launch. Reading it and writing the
temporary prompt file happens during `Start`, so `Start` can block on a slow
input reader. Grok's Messages stream reports reasoning text but no separate
reasoning token count, so `ReasoningOutputTokens` is zero.

Grok supports `Dir`, `Model`, `Profile`, sandbox/approval/permission controls,
tool filters, output schemas, resume, environment variables, and the full
bypass flag. `AddDirs`, `Images`, `Config`, `Enable`, `Disable`, `StrictConfig`,
`IgnoreUserConfig`, `IgnoreRules`, `CyberAccessProgram`, `RequireGitRepo`,
`OutputLastMessagePath`, `DangerouslyBypassHooks`, and `ResumeAll` return
`ErrInvalidRequest` because Grok has no equivalent option.

## Stdin input

```go
import "strings"

// Prompt via stdin only:
_, _ = runner.Run(ctx, codexcw.Request{Stdin: strings.NewReader("diga oi")})

// Prompt plus extra stdin context (wrapped in <stdin> markers):
_, _ = runner.Run(ctx, codexcw.Request{
	Prompt: "resuma o diff abaixo",
	Stdin:  strings.NewReader(largeDiff),
})
```

## Custom executable and environment

```go
runner := codexcw.New(
	codexcw.WithExecutable("/opt/codex/bin/codex"),
	codexcw.WithEnv("CODEX_HOME=/tmp/codex-home"),
)
```

## Account usage and limits

`GetAccountUsage` reads account limits and credits through `codex app-server`.
It accepts the same executable/env shape used by runners. `CODEX_HOME` defaults
to `~/.codex` when it is not set. `Timeout` bounds each JSON-RPC request; zero
or negative values use the 10-second default.

```go
usage, err := codexcw.GetAccountUsage(ctx, codexcw.AccountUsageRequest{
	Env: map[string]string{
		"CODEX_HOME": "/tmp/codex-home",
	},
	Timeout: 5 * time.Second,
})
if err != nil {
	log.Fatal(err)
}

if usage.Account != nil {
	fmt.Println("account:", usage.Account.Email)
}
if usage.RateLimits.Primary != nil {
	fmt.Println("primary used:", usage.RateLimits.Primary.UsedPercent)
}
if usage.TokenUsage != nil {
	fmt.Println("lifetime tokens:", usage.TokenUsage.Summary.LifetimeTokens)
}
```

`Account` and `TokenUsage` are nil when codex answers those reads with a
JSON-RPC error; transport errors and timeouts fail the whole call.

## Error handling

Errors are typed; use `errors.As` to inspect them.

```go
result, err := runner.Run(ctx, codexcw.Request{Prompt: "..."})
if err != nil {
	var exitErr *codexcw.ExitError
	var codexErr *codexcw.CodexError
	var claudeErr *codexcw.ClaudeError
	var grokErr *codexcw.GrokError
	var decodeErr *codexcw.DecodeError
	switch {
	case errors.As(err, &exitErr):
		fmt.Printf("%s exited %d: %s\n", exitErr.Agent, exitErr.Code, exitErr.Stderr)
	case errors.As(err, &codexErr):
		fmt.Println("codex reported an error:", codexErr.Error())
	case errors.As(err, &claudeErr):
		fmt.Println("claude reported an error:", claudeErr.Error())
	case errors.As(err, &grokErr):
		fmt.Println("grok reported an error:", grokErr.Error())
	case errors.As(err, &decodeErr):
		fmt.Printf("bad JSONL on line %d\n", decodeErr.Line)
	case errors.Is(err, codexcw.ErrPromptRequired):
		fmt.Println("prompt or stdin is required")
	default:
		fmt.Println("error:", err)
	}
}
_ = result
```

## Cancellation

```go
// Cancel a streaming session explicitly:
session, _ := runner.Start(ctx, codexcw.Request{Prompt: "..."})
go func() {
	time.Sleep(5 * time.Second)
	_ = session.Cancel()
}()
for range session.Events() {
}
_, _ = session.Wait()

// Or cancel through the context:
ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
defer cancel()
_, _ = runner.Run(ctx, codexcw.Request{Prompt: "..."})
```

---

See the [README](../../README.md) for the cross-language overview and
[AGENTS.md](../../AGENTS.md) for the project guide.
