# Architecture

`codexcw` is one Rust core wrapped by two thin FFI bindings, plus two fully
native ports — Go at the repo root and .NET in `dotnet/` — shipped to five
registries. The native ports reimplement the core's behavior idiomatically
(no FFI) and stay in lockstep through the shared spec and test fixtures.

## Core (`crates/codexcw`)

The core is an async (tokio) library that defines the shared contract and
implements all of it for the Rust crate and the FFI bindings:

- **`args`** builds the `codex exec` argv and stdin payload from a `Request`,
  faithfully reproducing flag order, the sandbox/approval config quoting, and the
  prompt/stdin wrapping. Inline output schemas are written to a temp file that is
  deleted when the run ends.
- **`claude`** implements the claude agent: it builds the
  `claude -p --output-format stream-json` argv and statefully normalizes the
  Claude event stream into the shared `Event` model (init becomes
  `thread.started` + `turn.started`, tool_use/tool_result pairs become
  `item.started`/`item.completed`, the final result becomes `turn.completed`
  or `turn.failed`), keeping the original Claude JSON in `raw`. Tool calls map
  to the shared item kinds: Bash to `command_execution`, Write/Edit to
  `file_change`, `mcp__*` to `mcp_tool_call`, WebSearch to `web_search`,
  Task/Agent (subagents) to `collab_tool_call`, TodoWrite to `plan_update`,
  and anything else to `tool_call`.
- **`grok`** builds Grok's `streaming-messages-json` invocation, buffers the
  prompt into a temporary file, applies sandbox and permission mappings, and
  rejects fields without a Grok equivalent.
- The Messages-compatible decoder used by Claude has a Grok dialect that maps
  `run_terminal_command`, file writes, web tools, subagents, plans, and MCP
  calls into the same item kinds while preserving every original JSON line.
- **`decoder` / `event`** parse each JSONL line into a typed `Event` while keeping
  the original JSON text in `raw` for forward compatibility. Unknown event and
  item types are preserved rather than dropped. The tolerance policy is shared
  by every implementation: a missing optional field keeps its zero value, and a
  field present with an incompatible type fails the line with a decode error.
- **`runner` / `session`** spawn the child process, stream decoded events over a
  bounded channel, capture a stderr tail, and classify the outcome. Error
  precedence is runtime error (decode / handler / cancel), terminal agent error
  event, then process-exit classification.
- **`group`** runs many requests with a bounded-concurrency semaphore and
  multiplexes their events.

The core depends on no FFI crate, so `cargo publish -p codexcw` ships a clean
library and the public API never leaks `napi`/`pyo3` types.

## Reading stream results

`usage` preserves the original wrapper's counters. For accounting, use
`invocation_usage` for a single call and `session_usage` for a cumulative
snapshot. Both are optional. Use the last available snapshot for the desired
scope. Adding snapshots from successive events can count the same tokens twice.

| Agent | Invocation usage | Session usage |
| --- | --- | --- |
| Codex | Available for a new thread. A resumed or forked thread has no starting balance in the stream. | The CLI reports cumulative thread counters, including cache writes. |
| Claude | Accumulated from per-model deltas across result frames, deduplicated by result index when supplied. A new session can also use its session totals. | The per-model snapshot includes subagents. Thinking tokens are part of output tokens. |
| Grok | The terminal Messages result reports usage for the invocation. | The Messages stream does not supply a cumulative session snapshot. |

Claude and Grok accept `include_partial_messages`. A partial event carries a
delta kind, block index and text or JSON fragment. Applications can render those
fragments while a tool call is in progress. The completed message still arrives.
Use the completed block for persistence. The raw event retains stream boundaries
and provider-specific fields. Claude's parent tool-use ID and task updates link
child messages to the tool that launched them. A Claude task notification may
include its summary, duration, tool count and token count. A failed result can also carry a
machine-readable failure reason before the first session event. When the CLI
returns a structured result, the terminal event and run report expose the JSON
value, including arrays, scalars and objects.

Codex emits checklist snapshots on `item.updated` and exposes web-search actions,
optional results and MCP arguments, results and errors on items. An omitted
search result list means the provider has not supplied results. An empty list
means it supplied zero results. A failed shell or MCP item may belong to a
successful turn. For Codex versions that emit message phases, commentary and
partial answers remain in the stream and the final answer populates the report.
Legacy unphased answers remain supported.

## Bindings

Both bindings translate the core to their ecosystem and reuse the same
**failed-session / outcome** pattern: methods do not reject on Codex run errors;
instead they return a result paired with an optional typed error that the
language wrapper raises.

- **Node (`bindings/node`)** uses napi-rs. The native classes expose `nextEvent`,
  `wait`, and friends; the hand-written `index.js` adds an `events()` async
  iterator, an optional `run(req, onEvent)` callback (pure JS, no thread-safe
  function), and the `CodexcwError` class.
- **Python (`bindings/python`)** uses PyO3. The native module is synchronous and
  blocks on a shared multi-threaded tokio runtime while releasing the GIL. The
  `codexcw` package adds the `Request` dataclass, typed exceptions, and — in
  `codexcw.aio` — an asyncio facade built on `asyncio.to_thread`.

## Native ports

Two implementations reproduce the same contract without touching the Rust
core, mapping it onto their platform's native process and concurrency
primitives:

- **Go (repo root)** builds on `os/exec` and channels. `cmd.WaitDelay` bounds
  the post-exit stdio drain, and the bounded event channel plus the collector
  goroutine implement the same backpressure contract as the core.
- **.NET (`dotnet/`)** builds on `System.Diagnostics.Process`,
  `System.Threading.Channels`, and `IAsyncEnumerable`. The collector writes to
  an unbounded internal channel that a forwarder task copies into the bounded
  public channel, so `WaitAsync` never depends on event consumption; a 1-second
  bounded drain mirrors Go's `WaitDelay`. Run failures surface as typed
  exceptions rooted at `CodexcwException` carrying the partial `RunResult`.

## Testing

A fake `codex`, `claude`, or `grok` shell script emits a fixed JSONL stream and
records its argv/stdin. The Rust integration tests, and the Node, Python, and
C# suites each keep a verbatim copy of the same fixture scripts, so every
implementation decodes identical streams without a real Codex install.
