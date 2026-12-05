package codexcw

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

// PermissionMode controls Claude or Grok permission behavior.
type PermissionMode string

const (
	// PermissionAcceptEdits auto-approves file edits inside the workspace.
	PermissionAcceptEdits PermissionMode = "acceptEdits"

	// PermissionAuto lets the selected agent choose when to request permission.
	PermissionAuto PermissionMode = "auto"

	// PermissionBypassPermissions skips all permission checks.
	PermissionBypassPermissions PermissionMode = "bypassPermissions"

	// PermissionManual requires explicit permission for tool use.
	PermissionManual PermissionMode = "manual"

	// PermissionPlan keeps the selected agent in read-only planning mode.
	PermissionPlan PermissionMode = "plan"

	// PermissionDontAsk denies any action that would prompt for approval.
	PermissionDontAsk PermissionMode = "dontAsk"
)

const (
	// ClaudeModelHaiku selects the latest Claude Haiku model.
	ClaudeModelHaiku = "haiku"

	// ClaudeModelSonnet selects the latest Claude Sonnet model.
	ClaudeModelSonnet = "sonnet"

	// ClaudeModelOpus selects the latest Claude Opus model.
	ClaudeModelOpus = "opus"

	// ClaudeModelFable selects the latest Claude Fable model.
	ClaudeModelFable = "fable"
)

func (r *Runner) prepareClaude(req Request) (_ []string, _ io.Reader, cleanup func(), err error) {
	if err := validateClaudeRequest(req); err != nil {
		return nil, nil, nil, err
	}

	schema := req.OutputSchema
	if req.OutputSchemaPath != "" {
		data, err := os.ReadFile(req.OutputSchemaPath)
		if err != nil {
			return nil, nil, nil, err
		}
		schema = data
	}

	args := []string{"-p", "--output-format", "stream-json", "--verbose"}
	if req.IncludePartialMessages {
		args = append(args, "--include-partial-messages")
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "--effort", req.Effort)
	}
	if req.PermissionMode != "" {
		args = append(args, "--permission-mode", string(req.PermissionMode))
	}
	for _, tool := range req.AllowedTools {
		args = append(args, "--allowed-tools", tool)
	}
	for _, tool := range req.DisallowedTools {
		args = append(args, "--disallowed-tools", tool)
	}
	if req.DangerouslyBypassSandbox {
		args = append(args, "--dangerously-skip-permissions")
	}
	if !req.Persistent {
		args = append(args, "--no-session-persistence")
	}
	for _, dir := range req.AddDirs {
		args = append(args, "--add-dir", dir)
	}
	if len(schema) > 0 {
		args = append(args, "--json-schema", string(schema))
	}
	if req.ResumeID != "" {
		args = append(args, "--resume", req.ResumeID)
	}
	if req.ResumeLast {
		args = append(args, "--continue")
	}

	return args, promptReader(req), nil, nil
}

func validateClaudeRequest(req Request) error {
	if req.Prompt == "" && req.Stdin == nil {
		return ErrPromptRequired
	}
	if len(req.OutputSchema) > 0 && req.OutputSchemaPath != "" {
		return fmt.Errorf("%w: output schema path and inline schema are mutually exclusive", ErrInvalidRequest)
	}
	if req.ResumeID != "" && req.ResumeLast {
		return fmt.Errorf("%w: resume id and resume last are mutually exclusive", ErrInvalidRequest)
	}

	unsupported := []struct {
		set  bool
		name string
	}{
		{len(req.Images) > 0, "images"},
		{req.Profile != "", "profile"},
		{req.Sandbox != "", "sandbox"},
		{req.Approval != "", "approval"},
		{len(req.Config) > 0, "config overrides"},
		{len(req.Enable) > 0, "enable flags"},
		{len(req.Disable) > 0, "disable flags"},
		{req.StrictConfig, "strict config"},
		{req.IgnoreUserConfig, "ignore user config"},
		{req.IgnoreRules, "ignore rules"},
		{req.CyberAccessProgram != "", "cyber access program"},
		{req.RequireGitRepo, "require git repo"},
		{req.OutputLastMessagePath != "", "output last message path"},
		{req.DangerouslyBypassHooks, "dangerously bypass hooks"},
		{req.ForkID != "", "fork id"},
		{req.ResumeAll, "resume all"},
	}
	for _, field := range unsupported {
		if field.set {
			return fmt.Errorf("%w: %s is not supported by the claude agent", ErrInvalidRequest, field.name)
		}
	}
	return nil
}

// claudeEventDecoder normalizes Messages-compatible streams into the shared
// Event model. Raw always keeps the original agent JSON line.
type claudeEventDecoder struct {
	agent          Agent
	pending        map[string]Item
	deliveredText  map[claudeMessageText]bool
	blockSequences map[string]uint64
	invocation     Usage
	seenResults    map[int]bool
}

// Result frames can replay a message from before the latest assistant block.
type claudeMessageText struct {
	parentToolUseID string
	text            string
}

func newClaudeEventDecoder() *claudeEventDecoder {
	return &claudeEventDecoder{
		agent:          AgentClaude,
		seenResults:    make(map[int]bool),
		pending:        make(map[string]Item),
		deliveredText:  make(map[claudeMessageText]bool),
		blockSequences: make(map[string]uint64),
	}
}

func newGrokEventDecoder() *claudeEventDecoder {
	return &claudeEventDecoder{
		agent:          AgentGrok,
		pending:        make(map[string]Item),
		deliveredText:  make(map[claudeMessageText]bool),
		blockSequences: make(map[string]uint64),
	}
}

type claudeWireEvent struct {
	Description          string                          `json:"description"`
	Summary              string                          `json:"summary"`
	ParentToolUseID      string                          `json:"parent_tool_use_id"`
	ResultIndex          *int                            `json:"result_index"`
	DeltaEvent           json.RawMessage                 `json:"event"`
	TaskID               string                          `json:"task_id"`
	RunID                string                          `json:"run_id"`
	ToolUseID            string                          `json:"tool_use_id"`
	Status               json.RawMessage                 `json:"status"`
	TaskPatch            json.RawMessage                 `json:"patch"`
	StructuredOutput     json.RawMessage                 `json:"structured_output"`
	StartupFailureReason string                          `json:"startup_failure_reason"`
	TerminalReason       string                          `json:"terminal_reason"`
	ModelUsageDelta      map[string]claudeWireModelUsage `json:"model_usage_since_last_result"`

	Type          string                          `json:"type"`
	Subtype       string                          `json:"subtype"`
	SessionID     string                          `json:"session_id"`
	Message       *claudeWireMessage              `json:"message"`
	IsError       bool                            `json:"is_error"`
	Result        string                          `json:"result"`
	Errors        []string                        `json:"errors"`
	Usage         *claudeWireUsage                `json:"usage"`
	TotalCostUSD  float64                         `json:"total_cost_usd"`
	ModelUsage    map[string]claudeWireModelUsage `json:"modelUsage"`
	ToolUseResult json.RawMessage                 `json:"tool_use_result"`
}

type claudeWireMessage struct {
	ID      string          `json:"id"`
	Content json.RawMessage `json:"content"`
}

type claudeWireBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type claudeWireUsage struct {
	TaskUsage
	OutputDetails struct {
		ThinkingTokens int64 `json:"thinking_tokens"`
	} `json:"output_tokens_details"`
	InputTokens              int64 `json:"input_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
	OutputTokens             int64 `json:"output_tokens"`
}

type claudeWireModelUsage struct {
	ReasoningOutputTokens    int64   `json:"thinkingTokens"`
	InputTokens              int64   `json:"inputTokens"`
	OutputTokens             int64   `json:"outputTokens"`
	CacheReadInputTokens     int64   `json:"cacheReadInputTokens"`
	CacheCreationInputTokens int64   `json:"cacheCreationInputTokens"`
	WebSearchRequests        int64   `json:"webSearchRequests"`
	CostUSD                  float64 `json:"costUSD"`
	ContextWindow            int64   `json:"contextWindow"`
	MaxOutputTokens          int64   `json:"maxOutputTokens"`
}

func (d *claudeEventDecoder) decode(line []byte, runID, threadID string, now time.Time) ([]Event, error) {
	raw := append(json.RawMessage(nil), line...)

	var wire claudeWireEvent
	if err := json.Unmarshal(line, &wire); err != nil {
		return nil, err
	}
	if wire.Type == "" {
		return nil, fmt.Errorf("missing event type")
	}

	base := Event{RunID: runID, ThreadID: threadID, ReceivedAt: now, Raw: raw, ParentToolUseID: wire.ParentToolUseID}
	if wire.SessionID != "" {
		base.ThreadID = wire.SessionID
	}

	switch wire.Type {
	case "stream_event":
		base.Delta = claudeStreamDelta(wire.DeltaEvent)
		return []Event{claudePassthrough(base, wire.Type)}, nil
	case "system":
		if strings.HasPrefix(wire.Subtype, "task_") {
			var status string
			_ = json.Unmarshal(wire.Status, &status)
			if status == "" {
				var patch struct{ Status string }
				_ = json.Unmarshal(wire.TaskPatch, &patch)
				status = patch.Status
			}
			base.Task = &TaskUpdate{
				Kind: wire.Subtype, ID: wire.TaskID, RunID: wire.RunID, ToolUseID: wire.ToolUseID,
				Status: status, Description: wire.Description, Summary: wire.Summary,
			}
			if wire.Usage != nil {
				base.Task.Usage = &wire.Usage.TaskUsage
			}
		}
		if wire.Subtype != "init" {
			return []Event{claudePassthrough(base, wire.Type)}, nil
		}
		started := base
		started.Type = EventThreadStarted
		started.ThreadStarted = &ThreadStartedEvent{ThreadID: wire.SessionID}
		turn := base
		turn.Type = EventTurnStarted
		turn.TurnStarted = &TurnStartedEvent{}
		return []Event{started, turn}, nil
	case "assistant":
		return d.decodeAssistant(base, &wire)
	case "user":
		return d.decodeUser(base, &wire)
	case "result":
		return d.decodeResult(base, &wire), nil
	default:
		return []Event{claudePassthrough(base, wire.Type)}, nil
	}
}

func claudeStreamDelta(raw json.RawMessage) *StreamDelta {
	var stream struct {
		Type  string
		Index *int
		Delta struct {
			Type, Text, Thinking, Signature string
			PartialJSON                     string `json:"partial_json"`
		}
	}
	if json.Unmarshal(raw, &stream) == nil && stream.Type != "" {
		delta := stream.Delta
		var text string
		switch delta.Type {
		case "text_delta":
			text = delta.Text
		case "thinking_delta":
			text = delta.Thinking
		case "signature_delta":
			text = delta.Signature
		case "input_json_delta":
			text = delta.PartialJSON
		}
		kind := stream.Type
		if stream.Type == "content_block_delta" && delta.Type != "" {
			kind = delta.Type
		}
		return &StreamDelta{Kind: kind, Text: text, Index: stream.Index}
	}
	return nil
}

func (d *claudeEventDecoder) decodeAssistant(base Event, wire *claudeWireEvent) ([]Event, error) {
	var events []Event
	for _, rawBlock := range claudeContentBlocks(wire.Message) {
		var block claudeWireBlock
		if err := json.Unmarshal(rawBlock, &block); err != nil {
			return nil, err
		}
		switch block.Type {
		case "text":
			d.deliveredText[claudeMessageText{wire.ParentToolUseID, block.Text}] = true
			events = append(events, claudeItemCompleted(base, Item{
				ID:     d.claudeBlockID(wire.Message.ID),
				Type:   ItemAgentMessage,
				Status: "completed",
				Raw:    append(json.RawMessage(nil), rawBlock...),
				Text:   block.Text,
			}))
		case "thinking":
			events = append(events, claudeItemCompleted(base, Item{
				ID:     d.claudeBlockID(wire.Message.ID),
				Type:   ItemReasoning,
				Status: "completed",
				Raw:    append(json.RawMessage(nil), rawBlock...),
				Text:   block.Thinking,
			}))
		case "tool_use", "server_tool_use":
			item := claudeToolItem(d.agent, block, rawBlock)
			d.pending[block.ID] = item
			started := base
			started.Type = EventItemStarted
			started.ItemStarted = &ItemEvent{Item: item}
			events = append(events, started)
		case "web_search_tool_result":
			item, ok := d.pending[block.ToolUseID]
			if !ok {
				continue
			}
			delete(d.pending, block.ToolUseID)
			item.Raw = append(json.RawMessage(nil), rawBlock...)
			item.AggregatedOutput = claudeToolResultText(block.Content, d.agent)
			item.Status = "completed"
			if block.IsError {
				item.Status = "failed"
			}
			events = append(events, claudeItemCompleted(base, item))
		}
	}
	if len(events) == 0 {
		return []Event{claudePassthrough(base, wire.Type)}, nil
	}
	return events, nil
}

func (d *claudeEventDecoder) decodeUser(base Event, wire *claudeWireEvent) ([]Event, error) {
	var events []Event
	for _, rawBlock := range claudeContentBlocks(wire.Message) {
		var block claudeWireBlock
		if err := json.Unmarshal(rawBlock, &block); err != nil {
			return nil, err
		}
		if block.Type != "tool_result" {
			continue
		}
		item, ok := d.pending[block.ToolUseID]
		if !ok {
			continue
		}
		delete(d.pending, block.ToolUseID)

		item.Raw = append(json.RawMessage(nil), rawBlock...)
		item.AggregatedOutput = claudeToolResultText(block.Content, d.agent)
		item.Status = "completed"
		if block.IsError {
			item.Status = "failed"
		}
		if item.Type == ItemCommandExecution {
			item.ExitCode = claudeCommandExitCode(block.Content, wire.ToolUseResult, d.agent)
			if d.agent == AgentGrok && item.ExitCode != nil && *item.ExitCode != 0 {
				item.Status = "failed"
			}
			if item.ExitCode == nil && !block.IsError {
				exitCode := 0
				item.ExitCode = &exitCode
			}
		}
		if item.Type == ItemFileChange && len(item.Changes) > 0 {
			if kind := claudeFileChangeKind(wire.ToolUseResult); kind != "" {
				item.Changes[0].Kind = kind
			}
		}
		if item.Type == ItemCollabToolCall {
			if agentID := claudeAgentID(wire.ToolUseResult, block.Content, d.agent); agentID != "" {
				item.ReceiverThreadIDs = []string{agentID}
			}
		}
		events = append(events, claudeItemCompleted(base, item))
	}
	if len(events) == 0 {
		return []Event{claudePassthrough(base, wire.Type)}, nil
	}
	return events, nil
}

func (d *claudeEventDecoder) decodeResult(base Event, wire *claudeWireEvent) []Event {
	usage := claudeResultUsage(wire)
	base.ResultIndex = wire.ResultIndex
	base.StructuredOutput = optionalJSON(wire.StructuredOutput)
	if d.agent == AgentGrok && (wire.Usage != nil || wire.ModelUsage != nil) {
		base.InvocationUsage = &usage
	}
	if d.agent == AgentClaude {
		if wire.ModelUsage != nil {
			session := modelTotals(wire.ModelUsage, nil)
			session.TotalCostUSD = wire.TotalCostUSD
			base.SessionUsage = &session
		}
		if wire.ModelUsageDelta != nil {
			if wire.ResultIndex == nil || !d.seenResults[*wire.ResultIndex] {
				d.invocation = modelTotals(wire.ModelUsageDelta, d.invocation.ModelUsage)
				if wire.ResultIndex != nil {
					d.seenResults[*wire.ResultIndex] = true
				}
			}
			snapshot := d.invocation
			base.InvocationUsage = &snapshot
		}
	}
	if wire.IsError {
		base.FailureReason = wire.StartupFailureReason
		if base.FailureReason == "" {
			base.FailureReason = wire.TerminalReason
		}
		if base.FailureReason == "" && wire.Subtype != "success" {
			base.FailureReason = wire.Subtype
		}
		message := wire.Result
		if message == "" && len(wire.Errors) > 0 {
			message = strings.Join(wire.Errors, "; ")
		}
		if message == "" {
			message = string(d.agent) + " run failed"
		}
		failed := base
		failed.Type = EventTurnFailed
		failed.TurnFailed = &TurnFailedEvent{
			Error: ErrorPayload{
				Message: message,
				Raw:     base.Raw,
			},
			Usage: usage,
		}
		return []Event{failed}
	}

	var events []Event
	key := claudeMessageText{wire.ParentToolUseID, wire.Result}
	if wire.Result != "" && !d.deliveredText[key] {
		d.deliveredText[key] = true
		events = append(events, claudeItemCompleted(base, Item{
			ID:     "result",
			Type:   ItemAgentMessage,
			Status: "completed",
			Raw:    base.Raw,
			Text:   wire.Result,
		}))
	}
	completed := base
	completed.Type = EventTurnCompleted
	completed.TurnCompleted = &TurnCompletedEvent{Usage: usage}
	return append(events, completed)
}

func claudeResultUsage(wire *claudeWireEvent) Usage {
	modelUsage := make(map[string]ModelUsage, len(wire.ModelUsage))
	for model, usage := range wire.ModelUsage {
		modelUsage[model] = ModelUsage(usage)
	}

	root := wire.Usage
	if root == nil {
		root = &claudeWireUsage{}
	}
	// result.usage covers the root agent only; modelUsage and the cost also
	// cover subagents. The full-run total comes from modelUsage when the agent
	// reports it.
	totalTokens := root.InputTokens +
		root.CacheCreationInputTokens +
		root.CacheReadInputTokens +
		root.OutputTokens
	if len(modelUsage) > 0 {
		totalTokens = 0
		for _, usage := range modelUsage {
			totalTokens += usage.InputTokens +
				usage.CacheCreationInputTokens +
				usage.CacheReadInputTokens +
				usage.OutputTokens
		}
	}

	return Usage{
		ReasoningOutputTokens:    root.OutputDetails.ThinkingTokens,
		InputTokens:              root.InputTokens,
		CachedInputTokens:        root.CacheReadInputTokens,
		CacheCreationInputTokens: root.CacheCreationInputTokens,
		OutputTokens:             root.OutputTokens,
		TotalTokens:              totalTokens,
		TotalCostUSD:             wire.TotalCostUSD,
		ModelUsage:               modelUsage,
	}
}

// Each result delta is disjoint, even when consecutive session totals are identical.
// Copy the previous map so an already-delivered event remains a stable snapshot.
func modelTotals(delta map[string]claudeWireModelUsage, previous map[string]ModelUsage) Usage {
	result := Usage{ModelUsage: make(map[string]ModelUsage, len(previous)+len(delta))}
	for name, m := range previous {
		result.ModelUsage[name] = m
	}
	for name, m := range delta {
		v := result.ModelUsage[name]
		v.InputTokens += m.InputTokens
		v.OutputTokens += m.OutputTokens
		v.ReasoningOutputTokens += m.ReasoningOutputTokens
		v.CacheReadInputTokens += m.CacheReadInputTokens
		v.CacheCreationInputTokens += m.CacheCreationInputTokens
		v.WebSearchRequests += m.WebSearchRequests
		v.CostUSD += m.CostUSD
		if m.ContextWindow != 0 {
			v.ContextWindow = m.ContextWindow
		}
		if m.MaxOutputTokens != 0 {
			v.MaxOutputTokens = m.MaxOutputTokens
		}
		result.ModelUsage[name] = v
	}
	for _, v := range result.ModelUsage {
		result.InputTokens += v.InputTokens
		result.OutputTokens += v.OutputTokens
		result.CachedInputTokens += v.CacheReadInputTokens
		result.CacheCreationInputTokens += v.CacheCreationInputTokens
		result.ReasoningOutputTokens += v.ReasoningOutputTokens
		result.TotalCostUSD += v.CostUSD
	}
	result.TotalTokens = result.InputTokens + result.CachedInputTokens + result.CacheCreationInputTokens + result.OutputTokens
	return result
}

func claudeAgentID(toolUseResult, content json.RawMessage, agent Agent) string {
	raw := toolUseResult
	if len(raw) == 0 && agent == AgentGrok {
		raw = grokNestedResult(content)
	}
	if len(raw) == 0 {
		return ""
	}
	var wire struct {
		AgentID    string `json:"agentId"`
		TaskID     string `json:"task_id"`
		SubagentID string `json:"subagent_id"`
	}
	if json.Unmarshal(raw, &wire) != nil {
		return ""
	}
	for _, id := range []string{wire.AgentID, wire.TaskID, wire.SubagentID} {
		if id != "" {
			return id
		}
	}
	return ""
}

func claudeToolItem(agent Agent, block claudeWireBlock, rawBlock json.RawMessage) Item {
	item := Item{
		ID:     block.ID,
		Status: "in_progress",
		Raw:    append(json.RawMessage(nil), rawBlock...),
	}

	var input struct {
		Command      string `json:"command"`
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		TargetFile   string `json:"target_file"`
		Path         string `json:"path"`
	}
	_ = json.Unmarshal(block.Input, &input)

	switch {
	case block.Name == "Bash" || block.Name == "run_terminal_command":
		item.Type = ItemCommandExecution
		item.Command = input.Command
	case block.Name == "Write" || block.Name == "Edit" || block.Name == "MultiEdit" ||
		block.Name == "NotebookEdit" || block.Name == "search_replace" || block.Name == "write":
		item.Type = ItemFileChange
		path := input.FilePath
		if path == "" {
			path = input.NotebookPath
		}
		if path == "" {
			path = input.TargetFile
		}
		if path == "" {
			path = input.Path
		}
		kind := "update"
		if block.Name == "Write" || block.Name == "write" {
			kind = "add"
		}
		item.Changes = []FileChange{{Path: path, Kind: kind}}
	case strings.HasPrefix(block.Name, "mcp__") || agent == AgentGrok && block.Name == "use_tool":
		item.Type = ItemMCPToolCall
	case block.Name == "WebSearch" || block.Name == "web_search" || block.Name == "web_fetch":
		item.Type = ItemWebSearch
	case block.Name == "Task" || block.Name == "Agent" || block.Name == "spawn_subagent":
		// "Task" is the legacy name of the subagent tool; current Claude
		// Code CLIs call it "Agent".
		item.Type = ItemCollabToolCall
		item.Tool = block.Name
	case block.Name == "TodoWrite" || block.Name == "todo_write":
		item.Type = ItemPlanUpdate
	default:
		item.Type = ItemToolCall
	}
	return item
}

func claudeContentBlocks(message *claudeWireMessage) []json.RawMessage {
	if message == nil || len(message.Content) == 0 {
		return nil
	}
	var blocks []json.RawMessage
	if json.Unmarshal(message.Content, &blocks) != nil {
		return nil
	}
	return blocks
}

func claudeToolResultText(raw json.RawMessage, agent Agent) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if agent == AgentGrok {
			var result struct {
				Output          []byte `json:"output"`
				OutputForPrompt string `json:"output_for_prompt"`
			}
			if json.Unmarshal([]byte(text), &result) == nil {
				if len(result.Output) > 0 {
					return string(result.Output)
				}
				if result.OutputForPrompt != "" {
					return result.OutputForPrompt
				}
			}
		}
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var parts []string
		for _, block := range blocks {
			if block.Type == "text" && block.Text != "" {
				parts = append(parts, block.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func claudeFileChangeKind(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var result struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return ""
	}
	switch result.Type {
	case "create":
		return "add"
	case "update":
		return "update"
	default:
		return ""
	}
}

func claudeCommandExitCode(content, toolUseResult json.RawMessage, agent Agent) *int {
	if agent == AgentGrok {
		if nested := grokNestedResult(content); len(nested) > 0 {
			toolUseResult = nested
		}
	}
	for _, raw := range []json.RawMessage{toolUseResult, content} {
		if len(raw) == 0 {
			continue
		}
		var result struct {
			ExitCode      *int `json:"exit_code"`
			ExitCodeCamel *int `json:"exitCode"`
		}
		if json.Unmarshal(raw, &result) == nil {
			switch {
			case result.ExitCode != nil:
				return result.ExitCode
			case result.ExitCodeCamel != nil:
				return result.ExitCodeCamel
			}
		}

		var text string
		if json.Unmarshal(raw, &text) != nil {
			text = claudeToolResultText(raw, agent)
		}
		if exitCode := claudeExitCodeFromText(text); exitCode != nil {
			return exitCode
		}
	}
	return nil
}

func grokNestedResult(raw json.RawMessage) json.RawMessage {
	var text string
	if len(raw) == 0 || json.Unmarshal(raw, &text) != nil {
		return nil
	}
	return json.RawMessage(text)
}

func claudeExitCodeFromText(text string) *int {
	const marker = "exit code "
	lower := strings.ToLower(text)
	index := strings.Index(lower, marker)
	if index == -1 {
		return nil
	}
	value := text[index+len(marker):]
	end := 0
	for end < len(value) && (value[end] == '-' || value[end] >= '0' && value[end] <= '9') {
		end++
	}
	if end == 0 {
		return nil
	}
	code, err := strconv.Atoi(value[:end])
	if err != nil {
		return nil
	}
	return &code
}

func (d *claudeEventDecoder) claudeBlockID(messageID string) string {
	sequence := d.blockSequences[messageID]
	d.blockSequences[messageID]++
	if messageID == "" {
		return fmt.Sprintf("block_%d", sequence)
	}
	return fmt.Sprintf("%s_%d", messageID, sequence)
}

func claudeItemCompleted(base Event, item Item) Event {
	base.Type = EventItemCompleted
	base.ItemCompleted = &ItemEvent{Item: item}
	return base
}

func claudePassthrough(base Event, eventType string) Event {
	base.Type = EventType(eventType)
	return base
}
