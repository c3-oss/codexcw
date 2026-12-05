package codexcw

import (
	"encoding/json"
	"time"
)

// EventType is the normalized top-level event type.
type EventType string

const (
	// EventThreadStarted is emitted when an agent creates or resumes a session.
	EventThreadStarted EventType = "thread.started"

	// EventTurnStarted is emitted when an agent turn begins.
	EventTurnStarted EventType = "turn.started"

	// EventTurnCompleted is emitted when an agent turn finishes successfully.
	EventTurnCompleted EventType = "turn.completed"

	// EventTurnFailed is emitted when an agent turn fails.
	EventTurnFailed EventType = "turn.failed"

	// EventItemStarted is emitted when an agent starts a streamed item.
	EventItemStarted EventType = "item.started"

	// EventItemUpdated is emitted when a streamed item changes.
	EventItemUpdated EventType = "item.updated"

	// EventItemCompleted is emitted when an agent completes a streamed item.
	EventItemCompleted EventType = "item.completed"

	// EventError is emitted for a top-level agent error.
	EventError EventType = "error"
)

// ItemType is the item.type field inside item.started and item.completed.
type ItemType string

const (
	// ItemAgentMessage carries assistant text.
	ItemAgentMessage ItemType = "agent_message"

	// ItemReasoning carries a Codex reasoning item.
	ItemReasoning ItemType = "reasoning"

	// ItemCommandExecution carries a shell command execution.
	ItemCommandExecution ItemType = "command_execution"

	// ItemFileChange carries file edits made by Codex.
	ItemFileChange ItemType = "file_change"

	// ItemMCPToolCall carries an MCP tool call.
	ItemMCPToolCall ItemType = "mcp_tool_call"

	// ItemWebSearch carries a web search operation.
	ItemWebSearch ItemType = "web_search"

	// ItemTodoList carries a Codex plan snapshot.
	ItemTodoList ItemType = "todo_list"

	// ItemPlanUpdate carries a Codex plan update.
	ItemPlanUpdate ItemType = "plan_update"

	// ItemToolCall carries a generic tool call from an agent.
	ItemToolCall ItemType = "tool_call"

	// ItemCollabToolCall carries a multi-agent collab tool call
	// (spawn/wait/send between agent threads).
	ItemCollabToolCall ItemType = "collab_tool_call"

	// ItemError carries an item-scoped Codex error.
	ItemError ItemType = "error"
)

// Event is one decoded or normalized agent JSONL event.
type Event struct {
	// StructuredOutput holds the structured result reported by the agent.
	StructuredOutput json.RawMessage
	// InvocationUsage reports usage attributable to this invocation when available.
	InvocationUsage *Usage
	// SessionUsage reports cumulative session usage when reported.
	SessionUsage *Usage
	// ParentToolUseID holds the parent tool call for a nested message.
	ParentToolUseID string
	// ResultIndex holds the native result index when present.
	ResultIndex *int
	// FailureReason holds the machine-readable reason for termination.
	FailureReason string
	// Delta holds the partial Messages stream payload.
	Delta *StreamDelta
	// Task holds the task lifecycle update.
	Task *TaskUpdate
	// Type is the normalized top-level event type.
	Type EventType

	// RunID is the wrapper-assigned run id.
	RunID string

	// ThreadID is the agent session or thread id once known.
	ThreadID string

	// ReceivedAt is the local time when the line was decoded.
	ReceivedAt time.Time

	// Raw is the original JSON event payload.
	Raw json.RawMessage

	// ThreadStarted is set for EventThreadStarted.
	ThreadStarted *ThreadStartedEvent

	// TurnStarted is set for EventTurnStarted.
	TurnStarted *TurnStartedEvent

	// TurnCompleted is set for EventTurnCompleted.
	TurnCompleted *TurnCompletedEvent

	// TurnFailed is set for EventTurnFailed.
	TurnFailed *TurnFailedEvent

	// ItemStarted is set for EventItemStarted.
	ItemStarted *ItemEvent

	// ItemUpdated is set for EventItemUpdated.
	ItemUpdated *ItemEvent

	// ItemCompleted is set for EventItemCompleted.
	ItemCompleted *ItemEvent

	// Error is set for EventError.
	Error *CodexErrorEvent
}

// ThreadStartedEvent carries the agent session or thread id.
type ThreadStartedEvent struct {
	// ThreadID is the agent session or thread identifier.
	ThreadID string `json:"thread_id"`
}

// TurnStartedEvent marks the start of a turn.
type TurnStartedEvent struct{}

// TurnCompletedEvent carries token usage for the completed turn.
type TurnCompletedEvent struct {
	// Usage is the usage reported by the selected agent.
	Usage Usage `json:"usage"`
}

// TurnFailedEvent carries the error payload for a failed agent turn.
type TurnFailedEvent struct {
	// Error describes the failed turn.
	Error ErrorPayload `json:"error"`

	// Usage is the usage reported before the turn failed.
	Usage Usage `json:"usage"`
}

// CodexErrorEvent carries a normalized top-level error event.
type CodexErrorEvent struct {
	// Message is the human-readable agent error text.
	Message string `json:"message"`

	// Raw is the raw nested error payload when present.
	Raw json.RawMessage `json:"-"`
}

// ErrorPayload is the common error object used by turn.failed.
type ErrorPayload struct {
	// Message is the human-readable error text.
	Message string `json:"message"`

	// Raw is the raw nested error payload.
	Raw json.RawMessage `json:"-"`
}

// Usage is usage information reported for a turn.
type Usage struct {
	// InputTokens is the number of input tokens consumed.
	InputTokens int64 `json:"input_tokens"`

	// CachedInputTokens is the number of cached input tokens.
	CachedInputTokens int64 `json:"cached_input_tokens"`

	// CacheCreationInputTokens is the number of tokens written to the agent's prompt cache.
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`

	// OutputTokens is the number of output tokens produced.
	OutputTokens int64 `json:"output_tokens"`

	// ReasoningOutputTokens is the number of reasoning output tokens.
	ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`

	// TotalTokens is the total token count for this usage snapshot, subagents
	// included. When the agent omits an explicit total it is derived: input
	// plus output tokens for Codex, and the per-model sums when Claude or Grok
	// reports model usage.
	TotalTokens int64 `json:"total_tokens"`

	// TotalCostUSD is the agent-reported cost of this snapshot in US dollars.
	TotalCostUSD float64 `json:"total_cost_usd"`

	// ModelUsage contains agent-reported usage grouped by model identifier.
	ModelUsage map[string]ModelUsage `json:"model_usage"`
}

// ModelUsage is usage and cost information for one model.
type ModelUsage struct {
	// ReasoningOutputTokens counts reported thinking tokens within output tokens.
	ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`

	// InputTokens is the number of input tokens consumed.
	InputTokens int64 `json:"input_tokens"`

	// OutputTokens is the number of output tokens produced.
	OutputTokens int64 `json:"output_tokens"`

	// CacheReadInputTokens is the number of tokens read from cache.
	CacheReadInputTokens int64 `json:"cache_read_input_tokens"`

	// CacheCreationInputTokens is the number of tokens written to cache.
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`

	// WebSearchRequests is the number of web search requests.
	WebSearchRequests int64 `json:"web_search_requests"`

	// CostUSD is the model cost in US dollars.
	CostUSD float64 `json:"cost_usd"`

	// ContextWindow is the model context-window size.
	ContextWindow int64 `json:"context_window"`

	// MaxOutputTokens is the model maximum output-token count.
	MaxOutputTokens int64 `json:"max_output_tokens"`
}

// ItemEvent wraps one item payload.
type ItemEvent struct {
	// Item is the typed projection of the nested item.
	Item Item `json:"item"`
}

// Item is a typed projection of the item payload. Raw remains authoritative.
type Item struct {
	// ID is the native or synthesized agent item id.
	ID string

	// Type is the normalized item type.
	Type ItemType

	// Status is the item status when the agent reports one.
	Status string

	// Raw is the original nested item payload.
	Raw json.RawMessage

	// Phase is the optional agent-message phase, such as final_answer.
	Phase string

	// WebSearch holds the action and available results of a Codex web search.
	WebSearch *WebSearch

	// MCP holds the details of a Codex MCP tool invocation.
	MCP *MCPCall

	// Todos holds the current checklist snapshot for a Codex todo_list.
	Todos []TodoStep

	// Text is assistant text for agent_message items.
	Text string

	// Message is error text for error items.
	Message string

	// Command is the shell command for command_execution items.
	Command string

	// AggregatedOutput is combined command output reported by the agent.
	AggregatedOutput string

	// ExitCode is the command exit code when available.
	ExitCode *int

	// Changes lists file edits for file_change items.
	Changes []FileChange

	// Tool is the collab operation (spawn_agent, wait, ...) for
	// collab_tool_call items.
	Tool string

	// SenderThreadID is the thread that issued a collab_tool_call item.
	SenderThreadID string

	// ReceiverThreadIDs lists the agent threads targeted by a
	// collab_tool_call item.
	ReceiverThreadIDs []string
}

// FileChange describes one file_change entry.
type FileChange struct {
	// Path is the absolute or workspace-relative file path.
	Path string `json:"path"`

	// Kind is the normalized change kind reported by the agent.
	Kind string `json:"kind"`
}

// StreamDelta describes a partial messages stream event.
type StreamDelta struct {
	// Kind holds the native event or delta kind.
	Kind string
	// Text holds incremental text, thinking, or JSON argument fragment.
	Text string
	// Index holds the content block index when supplied.
	Index *int
}

// TaskUpdate describes a task lifecycle event.
type TaskUpdate struct {
	// Description holds the task description emitted at startup.
	Description string
	// Summary holds the task completion summary.
	Summary string
	// Usage holds counters for this task when reported.
	Usage *TaskUsage
	// Kind holds the native event or delta kind.
	Kind string
	// ID holds the task identifier.
	ID string
	// RunID holds the identifier of the task run.
	RunID string
	// ToolUseID holds the tool call associated with this task.
	ToolUseID string
	// Status holds the native task status.
	Status string
}

// TaskUsage contains native counters scoped to a single agent task.
type TaskUsage struct {
	// DurationMS is the task duration in milliseconds.
	DurationMS int64 `json:"duration_ms"`
	// ToolUses counts tools used by this task.
	ToolUses int64 `json:"tool_uses"`
	// TotalTokens counts tokens attributed to this task.
	TotalTokens int64 `json:"total_tokens"`
}
