//! The claude agent: `claude -p` argument building and normalization of its
//! stream-json events into the shared [`Event`] model.

use std::collections::{HashMap, HashSet};
use std::time::SystemTime;

use serde::Deserialize;
use serde_json::value::RawValue;

use crate::args::{nonempty, prompt_bytes, Prepared};
use crate::error::Error;
use crate::event::{
    ErrorPayload, Event, EventKind, EventPayload, FileChange, Item, ItemKind, ModelUsage,
    StreamDelta, TaskUpdate, TaskUsage, Usage,
};
use crate::request::Request;

/// Validates a request and builds its `claude -p` invocation.
pub(crate) fn prepare_claude(req: &Request) -> Result<Prepared, Error> {
    validate_claude_request(req)?;

    let mut schema = req.output_schema.clone().filter(|s| !s.is_empty());
    if let Some(path) = req.output_schema_path.as_deref().filter(|p| !p.is_empty()) {
        let data = std::fs::read(path).map_err(|err| Error::Process(err.to_string()))?;
        schema = Some(data);
    }

    let mut args = vec![
        "-p".to_string(),
        "--output-format".to_string(),
        "stream-json".to_string(),
        "--verbose".to_string(),
    ];
    if req.include_partial_messages {
        args.push("--include-partial-messages".to_string());
    }
    if let Some(model) = nonempty(&req.model) {
        args.push("--model".to_string());
        args.push(model);
    }
    if let Some(effort) = nonempty(&req.effort) {
        args.push("--effort".to_string());
        args.push(effort);
    }
    if let Some(mode) = nonempty(&req.permission_mode) {
        args.push("--permission-mode".to_string());
        args.push(mode);
    }
    for tool in &req.allowed_tools {
        args.push("--allowed-tools".to_string());
        args.push(tool.clone());
    }
    for tool in &req.disallowed_tools {
        args.push("--disallowed-tools".to_string());
        args.push(tool.clone());
    }
    if req.dangerously_bypass_sandbox {
        args.push("--dangerously-skip-permissions".to_string());
    }
    if !req.persistent {
        args.push("--no-session-persistence".to_string());
    }
    for dir in &req.add_dirs {
        args.push("--add-dir".to_string());
        args.push(dir.clone());
    }
    if let Some(schema) = schema {
        args.push("--json-schema".to_string());
        args.push(String::from_utf8_lossy(&schema).into_owned());
    }
    if let Some(id) = req.resume_id.as_deref().filter(|id| !id.is_empty()) {
        args.push("--resume".to_string());
        args.push(id.to_string());
    }
    if req.resume_last {
        args.push("--continue".to_string());
    }

    Ok(Prepared {
        args,
        stdin: prompt_bytes(req),
        temp_files: Vec::new(),
        current_dir: req.dir.clone().filter(|d| !d.is_empty()),
    })
}

pub(crate) fn validate_claude_request(req: &Request) -> Result<(), Error> {
    if req.prompt.is_empty() && req.stdin.is_none() {
        return Err(Error::PromptRequired);
    }
    let inline_schema = req.output_schema.as_ref().is_some_and(|s| !s.is_empty());
    let schema_path = req
        .output_schema_path
        .as_deref()
        .is_some_and(|p| !p.is_empty());
    if inline_schema && schema_path {
        return Err(Error::invalid(
            "output schema path and inline schema are mutually exclusive",
        ));
    }
    let resume_id = req.resume_id.as_deref().is_some_and(|id| !id.is_empty());
    if resume_id && req.resume_last {
        return Err(Error::invalid(
            "resume id and resume last are mutually exclusive",
        ));
    }

    let unsupported: [(bool, &str); 16] = [
        (!req.images.is_empty(), "images"),
        (
            req.profile.as_deref().is_some_and(|p| !p.is_empty()),
            "profile",
        ),
        (req.sandbox.is_some(), "sandbox"),
        (req.approval.is_some(), "approval"),
        (!req.config.is_empty(), "config overrides"),
        (!req.enable.is_empty(), "enable flags"),
        (!req.disable.is_empty(), "disable flags"),
        (req.strict_config, "strict config"),
        (req.ignore_user_config, "ignore user config"),
        (req.ignore_rules, "ignore rules"),
        (req.cyber_access_program.is_some(), "cyber access program"),
        (req.require_git_repo, "require git repo"),
        (
            req.output_last_message_path
                .as_deref()
                .is_some_and(|p| !p.is_empty()),
            "output last message path",
        ),
        (req.dangerously_bypass_hooks, "dangerously bypass hooks"),
        (nonempty(&req.fork_id).is_some(), "fork id"),
        (req.resume_all, "resume all"),
    ];
    for (set, name) in unsupported {
        if set {
            return Err(Error::invalid(format!(
                "{name} is not supported by the claude agent"
            )));
        }
    }
    Ok(())
}

/// Normalizes Messages-compatible JSONL into the shared [`Event`] model.
pub(crate) struct ClaudeDecoder {
    dialect: MessageDialect,
    pending: HashMap<String, Item>,
    block_indexes: HashMap<String, usize>,
    delivered_text: HashSet<(String, String)>,
    invocation: Usage,
    seen_results: HashSet<i32>,
}

#[derive(Clone, Copy, Default, PartialEq, Eq)]
enum MessageDialect {
    #[default]
    Claude,
    Grok,
}

impl MessageDialect {
    fn name(self) -> &'static str {
        match self {
            MessageDialect::Claude => "claude",
            MessageDialect::Grok => "grok",
        }
    }
}

impl Default for ClaudeDecoder {
    fn default() -> Self {
        Self {
            dialect: MessageDialect::Claude,
            pending: HashMap::new(),
            block_indexes: HashMap::new(),
            delivered_text: HashSet::new(),
            invocation: Usage::default(),
            seen_results: HashSet::new(),
        }
    }
}

#[derive(Deserialize)]
struct WireEvent {
    description: Option<String>,
    summary: Option<String>,
    parent_tool_use_id: Option<String>,
    result_index: Option<i32>,
    structured_output: Option<serde_json::Value>,
    model_usage_since_last_result: Option<HashMap<String, ModelUsage>>,
    startup_failure_reason: Option<String>,
    terminal_reason: Option<String>,
    event: Option<serde_json::Value>,
    task_id: Option<String>,
    run_id: Option<String>,
    tool_use_id: Option<String>,
    status: Option<serde_json::Value>,
    patch: Option<serde_json::Value>,

    #[serde(rename = "type")]
    kind: Option<String>,
    #[serde(default)]
    subtype: String,
    #[serde(default)]
    session_id: String,
    #[serde(default)]
    message: Option<WireMessage>,
    #[serde(default)]
    is_error: bool,
    #[serde(default)]
    result: Option<String>,
    #[serde(default)]
    errors: Vec<String>,
    #[serde(default)]
    usage: Option<WireUsage>,
    #[serde(default)]
    total_cost_usd: f64,
    #[serde(default, rename = "modelUsage")]
    model_usage: Option<HashMap<String, ModelUsage>>,
    #[serde(default)]
    tool_use_result: Option<Box<RawValue>>,
}

#[derive(Deserialize)]
struct WireMessage {
    #[serde(default)]
    id: String,
    #[serde(default)]
    content: Option<Box<RawValue>>,
}

#[derive(Deserialize)]
struct WireBlock {
    #[serde(rename = "type", default)]
    kind: String,
    #[serde(default)]
    text: String,
    #[serde(default)]
    thinking: String,
    #[serde(default)]
    id: String,
    #[serde(default)]
    name: String,
    #[serde(default)]
    input: Option<Box<RawValue>>,
    #[serde(default)]
    tool_use_id: String,
    #[serde(default)]
    content: Option<Box<RawValue>>,
    #[serde(default)]
    is_error: bool,
}

#[derive(Deserialize, Default)]
struct WireUsage {
    #[serde(flatten)]
    task: TaskUsage,
    output_tokens_details: Option<serde_json::Value>,
    #[serde(default)]
    input_tokens: i64,
    #[serde(default)]
    cache_creation_input_tokens: i64,
    #[serde(default)]
    cache_read_input_tokens: i64,
    #[serde(default)]
    output_tokens: i64,
}

#[derive(Deserialize, Default)]
struct WireToolInput {
    #[serde(default)]
    command: String,
    #[serde(default)]
    file_path: String,
    #[serde(default)]
    notebook_path: String,
    #[serde(default)]
    target_file: String,
    #[serde(default)]
    path: String,
}

impl ClaudeDecoder {
    pub(crate) fn grok() -> Self {
        Self {
            dialect: MessageDialect::Grok,
            ..Self::default()
        }
    }

    pub(crate) fn decode(
        &mut self,
        line: &[u8],
        run_id: &str,
        thread_id: &str,
        now: SystemTime,
    ) -> Result<Vec<Event>, String> {
        let raw = String::from_utf8_lossy(line).into_owned();
        let wire: WireEvent = serde_json::from_slice(line).map_err(|err| err.to_string())?;
        let kind = wire.kind.clone().unwrap_or_default();
        if kind.is_empty() {
            return Err("missing event type".to_string());
        }

        let mut base = Event {
            kind: EventKind::Other(kind.clone()),
            run_id: run_id.to_string(),
            thread_id: thread_id.to_string(),
            received_at: now,
            raw,
            payload: EventPayload::Other,
            parent_tool_use_id: wire.parent_tool_use_id.clone().unwrap_or_default(),
            ..Event::default()
        };
        if !wire.session_id.is_empty() {
            base.thread_id = wire.session_id.clone();
        }

        match kind.as_str() {
            "stream_event" => {
                base.delta = wire.event.as_ref().and_then(stream_delta);
                Ok(vec![base])
            }
            "system" if wire.subtype.starts_with("task_") => {
                base.task = Some(TaskUpdate {
                    description: wire.description.unwrap_or_default(),
                    summary: wire.summary.unwrap_or_default(),
                    usage: wire.usage.map(|u| u.task),
                    kind: wire.subtype,
                    id: wire.task_id.unwrap_or_default(),
                    run_id: wire.run_id.unwrap_or_default(),
                    tool_use_id: wire.tool_use_id.unwrap_or_default(),
                    status: wire
                        .status
                        .as_ref()
                        .and_then(|v| v.as_str())
                        .or_else(|| wire.patch.as_ref().and_then(|v| v["status"].as_str()))
                        .unwrap_or_default()
                        .into(),
                });
                Ok(vec![base])
            }
            "system" if wire.subtype == "init" => {
                let mut started = base.clone();
                started.kind = EventKind::ThreadStarted;
                started.payload = EventPayload::ThreadStarted {
                    thread_id: wire.session_id.clone(),
                };
                let mut turn = base;
                turn.kind = EventKind::TurnStarted;
                turn.payload = EventPayload::TurnStarted;
                Ok(vec![started, turn])
            }
            "assistant" => self.decode_assistant(base, &wire),
            "user" => self.decode_user(base, &wire),
            "result" => Ok(self.decode_result(base, &wire)),
            _ => Ok(vec![base]),
        }
    }

    fn decode_assistant(&mut self, base: Event, wire: &WireEvent) -> Result<Vec<Event>, String> {
        let mut events = Vec::new();
        let message_id = wire.message.as_ref().map(|m| m.id.as_str()).unwrap_or("");
        for raw_block in content_blocks(wire.message.as_ref()) {
            let block: WireBlock =
                serde_json::from_str(raw_block.get()).map_err(|err| err.to_string())?;
            match block.kind.as_str() {
                "text" => {
                    self.delivered_text
                        .insert((base.parent_tool_use_id.clone(), block.text.clone()));
                    events.push(item_completed(
                        &base,
                        Item {
                            id: self.next_block_id(message_id),
                            kind: ItemKind::AgentMessage,
                            status: "completed".to_string(),
                            raw: raw_block.get().to_string(),
                            text: block.text,
                            ..Default::default()
                        },
                    ));
                }
                "thinking" => {
                    events.push(item_completed(
                        &base,
                        Item {
                            id: self.next_block_id(message_id),
                            kind: ItemKind::Reasoning,
                            status: "completed".to_string(),
                            raw: raw_block.get().to_string(),
                            text: block.thinking,
                            ..Default::default()
                        },
                    ));
                }
                "tool_use" | "server_tool_use" => {
                    let item = tool_item(self.dialect, &block, raw_block.get());
                    self.pending.insert(block.id.clone(), item.clone());
                    let mut started = base.clone();
                    started.kind = EventKind::ItemStarted;
                    started.payload = EventPayload::ItemStarted(item);
                    events.push(started);
                }
                "web_search_tool_result" => {
                    let Some(mut item) = self.pending.remove(&block.tool_use_id) else {
                        continue;
                    };
                    item.raw = raw_block.get().to_string();
                    item.aggregated_output =
                        tool_result_text(block.content.as_deref(), self.dialect);
                    item.status = if block.is_error {
                        "failed".to_string()
                    } else {
                        "completed".to_string()
                    };
                    events.push(item_completed(&base, item));
                }
                _ => {}
            }
        }
        if events.is_empty() {
            return Ok(vec![base]);
        }
        Ok(events)
    }

    fn decode_user(&mut self, base: Event, wire: &WireEvent) -> Result<Vec<Event>, String> {
        let mut events = Vec::new();
        for raw_block in content_blocks(wire.message.as_ref()) {
            let block: WireBlock =
                serde_json::from_str(raw_block.get()).map_err(|err| err.to_string())?;
            if block.kind != "tool_result" {
                continue;
            }
            let Some(mut item) = self.pending.remove(&block.tool_use_id) else {
                continue;
            };
            item.raw = raw_block.get().to_string();
            item.aggregated_output = tool_result_text(block.content.as_deref(), self.dialect);
            item.status = if block.is_error {
                "failed".to_string()
            } else {
                "completed".to_string()
            };
            if item.kind == ItemKind::CommandExecution {
                item.exit_code =
                    command_exit_code(wire.tool_use_result.as_deref(), &block, self.dialect)
                        .or((!block.is_error).then_some(0));
                if self.dialect == MessageDialect::Grok
                    && item.exit_code.is_some_and(|code| code != 0)
                {
                    item.status = "failed".into();
                }
            }
            if item.kind == ItemKind::FileChange && !item.changes.is_empty() {
                if let Some(kind) = file_change_kind(wire.tool_use_result.as_deref()) {
                    item.changes[0].kind = kind;
                }
            }
            if item.kind == ItemKind::CollabToolCall {
                if let Some(agent_id) = collab_agent_id(
                    wire.tool_use_result.as_deref(),
                    block.content.as_deref(),
                    self.dialect,
                ) {
                    item.receiver_thread_ids = vec![agent_id];
                }
            }
            events.push(item_completed(&base, item));
        }
        if events.is_empty() {
            return Ok(vec![base]);
        }
        Ok(events)
    }

    fn decode_result(&mut self, mut base: Event, wire: &WireEvent) -> Vec<Event> {
        let result_text = wire.result.clone().unwrap_or_default();
        let usage = result_usage(wire);
        base.result_index = wire.result_index;
        base.structured_output = wire.structured_output.clone();
        if self.dialect == MessageDialect::Grok
            && (wire.usage.is_some() || wire.model_usage.is_some())
        {
            base.invocation_usage = Some(usage.clone());
        }
        if self.dialect == MessageDialect::Claude {
            if let Some(models) = &wire.model_usage {
                let mut session = model_totals(models.clone());
                session.total_cost_usd = wire.total_cost_usd;
                base.session_usage = Some(session);
            }
            if let Some(delta) = &wire.model_usage_since_last_result {
                if wire
                    .result_index
                    .is_none_or(|index| self.seen_results.insert(index))
                {
                    let mut models = std::mem::take(&mut self.invocation.model_usage);
                    for (key, m) in delta {
                        let v = models.entry(key.clone()).or_default();
                        v.input_tokens += m.input_tokens;
                        v.output_tokens += m.output_tokens;
                        v.reasoning_output_tokens += m.reasoning_output_tokens;
                        v.cache_read_input_tokens += m.cache_read_input_tokens;
                        v.cache_creation_input_tokens += m.cache_creation_input_tokens;
                        v.web_search_requests += m.web_search_requests;
                        v.cost_usd += m.cost_usd;
                        if m.context_window != 0 {
                            v.context_window = m.context_window;
                        }
                        if m.max_output_tokens != 0 {
                            v.max_output_tokens = m.max_output_tokens;
                        }
                    }
                    self.invocation = model_totals(models);
                }
                base.invocation_usage = Some(self.invocation.clone());
            }
        }
        if wire.is_error {
            base.failure_reason = [
                wire.startup_failure_reason.as_deref(),
                wire.terminal_reason.as_deref(),
                (wire.subtype != "success").then_some(wire.subtype.as_str()),
            ]
            .into_iter()
            .flatten()
            .find(|s| !s.is_empty())
            .unwrap_or_default()
            .to_owned();
            let message = if !result_text.is_empty() {
                result_text
            } else if !wire.errors.is_empty() {
                wire.errors.join("; ")
            } else {
                format!("{} run failed", self.dialect.name())
            };
            let mut failed = base.clone();
            failed.kind = EventKind::TurnFailed;
            failed.payload = EventPayload::TurnFailed {
                error: ErrorPayload {
                    message,
                    raw: base.raw,
                },
                usage,
            };
            return vec![failed];
        }

        let mut events = Vec::new();
        if !result_text.is_empty()
            && self
                .delivered_text
                .insert((base.parent_tool_use_id.clone(), result_text.clone()))
        {
            events.push(item_completed(
                &base,
                Item {
                    id: "result".to_string(),
                    kind: ItemKind::AgentMessage,
                    status: "completed".to_string(),
                    raw: base.raw.clone(),
                    text: result_text,
                    ..Default::default()
                },
            ));
        }
        let mut completed = base;
        completed.kind = EventKind::TurnCompleted;
        completed.payload = EventPayload::TurnCompleted { usage };
        events.push(completed);
        events
    }

    fn next_block_id(&mut self, message_id: &str) -> String {
        let index = self
            .block_indexes
            .entry(message_id.to_string())
            .or_default();
        let id = block_id(message_id, *index);
        *index += 1;
        id
    }
}

fn stream_delta(stream: &serde_json::Value) -> Option<StreamDelta> {
    let native = stream["type"].as_str()?;
    let delta = &stream["delta"];
    let kind = if native == "content_block_delta" {
        delta["type"].as_str().unwrap_or(native)
    } else {
        native
    };
    let field = match kind {
        "text_delta" => "text",
        "thinking_delta" => "thinking",
        "input_json_delta" => "partial_json",
        "signature_delta" => "signature",
        _ => "",
    };
    Some(StreamDelta {
        kind: kind.into(),
        text: delta[field].as_str().unwrap_or_default().into(),
        index: stream["index"].as_i64().and_then(|i| i32::try_from(i).ok()),
    })
}

fn model_totals(models: HashMap<String, ModelUsage>) -> Usage {
    let mut result = Usage {
        model_usage: models,
        ..Default::default()
    };
    for m in result.model_usage.values() {
        result.input_tokens += m.input_tokens;
        result.output_tokens += m.output_tokens;
        result.cached_input_tokens += m.cache_read_input_tokens;
        result.cache_creation_input_tokens += m.cache_creation_input_tokens;
        result.reasoning_output_tokens += m.reasoning_output_tokens;
        result.total_cost_usd += m.cost_usd;
    }
    result.total_tokens = result.input_tokens
        + result.output_tokens
        + result.cached_input_tokens
        + result.cache_creation_input_tokens;
    result
}

fn result_usage(wire: &WireEvent) -> Usage {
    let empty = WireUsage::default();
    let root = wire.usage.as_ref().unwrap_or(&empty);
    let model_usage = wire.model_usage.clone().unwrap_or_default();
    // result.usage covers the root agent only; modelUsage and the cost also
    // cover subagents. The full-run total comes from modelUsage when the agent
    // reports it.
    let mut total_tokens = root.input_tokens
        + root.cache_creation_input_tokens
        + root.cache_read_input_tokens
        + root.output_tokens;
    if !model_usage.is_empty() {
        total_tokens = model_usage
            .values()
            .map(|usage| {
                usage.input_tokens
                    + usage.cache_creation_input_tokens
                    + usage.cache_read_input_tokens
                    + usage.output_tokens
            })
            .sum();
    }

    Usage {
        input_tokens: root.input_tokens,
        cache_creation_input_tokens: root.cache_creation_input_tokens,
        cached_input_tokens: root.cache_read_input_tokens,
        output_tokens: root.output_tokens,
        total_tokens,
        total_cost_usd: wire.total_cost_usd,
        model_usage,
        reasoning_output_tokens: root
            .output_tokens_details
            .as_ref()
            .and_then(|v| v["thinking_tokens"].as_i64())
            .unwrap_or_default(),
    }
}

fn collab_agent_id(
    tool_use_result: Option<&RawValue>,
    content: Option<&RawValue>,
    dialect: MessageDialect,
) -> Option<String> {
    #[derive(serde::Deserialize)]
    struct Wire {
        #[serde(rename = "agentId", default)]
        agent_id: String,
        #[serde(default)]
        task_id: String,
        #[serde(default)]
        subagent_id: String,
    }
    let raw = match (tool_use_result, dialect) {
        (Some(raw), _) => raw.get().to_string(),
        (None, MessageDialect::Grok) => nested_grok_result(content?)?,
        (None, MessageDialect::Claude) => return None,
    };
    let wire: Wire = serde_json::from_str(&raw).ok()?;
    [wire.agent_id, wire.task_id, wire.subagent_id]
        .into_iter()
        .find(|value| !value.is_empty())
}

fn tool_item(dialect: MessageDialect, block: &WireBlock, raw_block: &str) -> Item {
    let input: WireToolInput = block
        .input
        .as_deref()
        .and_then(|raw| serde_json::from_str(raw.get()).ok())
        .unwrap_or_default();

    let mut item = Item {
        id: block.id.clone(),
        status: "in_progress".to_string(),
        raw: raw_block.to_string(),
        ..Default::default()
    };

    match block.name.as_str() {
        "Bash" | "run_terminal_command" => {
            item.kind = ItemKind::CommandExecution;
            item.command = input.command;
        }
        "Write" | "Edit" | "MultiEdit" | "NotebookEdit" | "search_replace" | "write" => {
            item.kind = ItemKind::FileChange;
            let path = if input.file_path.is_empty() {
                if input.notebook_path.is_empty() {
                    if input.target_file.is_empty() {
                        input.path
                    } else {
                        input.target_file
                    }
                } else {
                    input.notebook_path
                }
            } else {
                input.file_path
            };
            let kind = if block.name == "Write" || block.name == "write" {
                "add"
            } else {
                "update"
            };
            item.changes = vec![FileChange {
                path,
                kind: kind.to_string(),
            }];
        }
        "WebSearch" | "web_search" | "web_fetch" => item.kind = ItemKind::WebSearch,
        // "Task" is the legacy name of the subagent tool; current Claude
        // Code CLIs call it "Agent".
        "Task" | "Agent" | "spawn_subagent" => {
            item.kind = ItemKind::CollabToolCall;
            item.tool = block.name.clone();
        }
        "TodoWrite" | "todo_write" => item.kind = ItemKind::PlanUpdate,
        "use_tool" if dialect == MessageDialect::Grok => item.kind = ItemKind::McpToolCall,
        name if name.starts_with("mcp__") => item.kind = ItemKind::McpToolCall,
        _ => item.kind = ItemKind::ToolCall,
    }
    item
}

fn content_blocks(message: Option<&WireMessage>) -> Vec<Box<RawValue>> {
    message
        .and_then(|m| m.content.as_deref())
        .and_then(|raw| serde_json::from_str::<Vec<Box<RawValue>>>(raw.get()).ok())
        .unwrap_or_default()
}

fn tool_result_text(raw: Option<&RawValue>, dialect: MessageDialect) -> String {
    let Some(raw) = raw else {
        return String::new();
    };
    if let Ok(text) = serde_json::from_str::<String>(raw.get()) {
        if dialect == MessageDialect::Grok {
            #[derive(Deserialize)]
            struct GrokResult {
                #[serde(default)]
                output: Vec<u8>,
                #[serde(default)]
                output_for_prompt: String,
            }
            if let Ok(result) = serde_json::from_str::<GrokResult>(&text) {
                if !result.output.is_empty() {
                    return String::from_utf8_lossy(&result.output).into_owned();
                }
                if !result.output_for_prompt.is_empty() {
                    return result.output_for_prompt;
                }
            }
        }
        return text;
    }

    #[derive(Deserialize)]
    struct TextBlock {
        #[serde(rename = "type", default)]
        kind: String,
        #[serde(default)]
        text: String,
    }

    if let Ok(blocks) = serde_json::from_str::<Vec<TextBlock>>(raw.get()) {
        return blocks
            .into_iter()
            .filter(|b| b.kind == "text" && !b.text.is_empty())
            .map(|b| b.text)
            .collect::<Vec<_>>()
            .join("\n");
    }
    String::new()
}

fn file_change_kind(raw: Option<&RawValue>) -> Option<String> {
    #[derive(Deserialize)]
    struct ToolUseResult {
        #[serde(rename = "type", default)]
        kind: String,
    }

    let result: ToolUseResult = serde_json::from_str(raw?.get()).ok()?;
    match result.kind.as_str() {
        "create" => Some("add".to_string()),
        "update" => Some("update".to_string()),
        _ => None,
    }
}

fn command_exit_code(
    raw: Option<&RawValue>,
    block: &WireBlock,
    dialect: MessageDialect,
) -> Option<i32> {
    #[derive(Deserialize)]
    struct ToolUseResult {
        #[serde(default, alias = "exitCode")]
        exit_code: Option<i32>,
    }

    if let Some(raw) = raw {
        if let Ok(result) = serde_json::from_str::<ToolUseResult>(raw.get()) {
            if result.exit_code.is_some() {
                return result.exit_code;
            }
        }
        if let Ok(text) = serde_json::from_str::<String>(raw.get()) {
            if let Some(code) = exit_code_from_text(&text) {
                return Some(code);
            }
        }
    }
    if dialect == MessageDialect::Grok {
        if let Some(raw) = block.content.as_deref().and_then(nested_grok_result) {
            if let Ok(result) = serde_json::from_str::<ToolUseResult>(&raw) {
                if result.exit_code.is_some() {
                    return result.exit_code;
                }
            }
        }
    }
    exit_code_from_text(&tool_result_text(block.content.as_deref(), dialect))
}

fn nested_grok_result(raw: &RawValue) -> Option<String> {
    serde_json::from_str::<String>(raw.get()).ok()
}

fn exit_code_from_text(text: &str) -> Option<i32> {
    let suffix = text.rsplit_once("Exit code ")?.1;
    let code = suffix
        .split(|ch: char| !ch.is_ascii_digit() && ch != '-')
        .next()?;
    code.parse().ok()
}

fn block_id(message_id: &str, index: usize) -> String {
    if message_id.is_empty() {
        format!("block_{index}")
    } else {
        format!("{message_id}_{index}")
    }
}

fn item_completed(base: &Event, item: Item) -> Event {
    let mut event = base.clone();
    event.kind = EventKind::ItemCompleted;
    event.payload = EventPayload::ItemCompleted(item);
    event
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::request::{claude_model, Request};

    #[test]
    fn claude_model_aliases_match_the_cli() {
        assert_eq!(claude_model::HAIKU, "haiku");
        assert_eq!(claude_model::SONNET, "sonnet");
        assert_eq!(claude_model::OPUS, "opus");
        assert_eq!(claude_model::FABLE, "fable");
    }

    #[test]
    fn builds_claude_args() {
        let req = Request {
            prompt: "diga oi".to_string(),
            model: Some("haiku".to_string()),
            effort: Some("max".to_string()),
            permission_mode: Some("acceptEdits".to_string()),
            allowed_tools: vec!["Bash(git *)".to_string()],
            disallowed_tools: vec!["WebSearch".to_string()],
            add_dirs: vec!["/other".to_string()],
            output_schema: Some(br#"{"type":"object"}"#.to_vec()),
            dangerously_bypass_sandbox: true,
            ..Default::default()
        };
        let prepared = prepare_claude(&req).unwrap();
        assert_eq!(prepared.stdin, b"diga oi");
        assert!(prepared.temp_files.is_empty());
        for want in [
            "-p",
            "--output-format",
            "stream-json",
            "--verbose",
            "--model",
            "haiku",
            "--effort",
            "max",
            "--permission-mode",
            "acceptEdits",
            "--allowed-tools",
            "Bash(git *)",
            "--disallowed-tools",
            "WebSearch",
            "--dangerously-skip-permissions",
            "--no-session-persistence",
            "--add-dir",
            "/other",
            "--json-schema",
            r#"{"type":"object"}"#,
        ] {
            assert!(
                prepared.args.contains(&want.to_string()),
                "missing arg: {want}"
            );
        }
    }

    #[test]
    fn builds_resume_args_and_current_dir() {
        let req = Request {
            prompt: "continue".to_string(),
            dir: Some("/work".to_string()),
            resume_id: Some("sess-1".to_string()),
            persistent: true,
            ..Default::default()
        };
        let prepared = prepare_claude(&req).unwrap();
        assert_eq!(prepared.current_dir.as_deref(), Some("/work"));
        let resume_index = prepared.args.iter().position(|a| a == "--resume").unwrap();
        assert_eq!(prepared.args[resume_index + 1], "sess-1");
        assert!(!prepared
            .args
            .contains(&"--no-session-persistence".to_string()));
    }

    #[test]
    fn rejects_codex_only_fields() {
        for req in [
            Request {
                prompt: "x".to_string(),
                sandbox: Some(crate::request::SandboxMode::ReadOnly),
                ..Default::default()
            },
            Request {
                prompt: "x".to_string(),
                profile: Some("work".to_string()),
                ..Default::default()
            },
            Request {
                prompt: "x".to_string(),
                images: vec!["a.png".to_string()],
                ..Default::default()
            },
            Request {
                prompt: "x".to_string(),
                cyber_access_program: Some(crate::request::CyberAccessProgram::Standard),
                ..Default::default()
            },
            Request {
                prompt: "x".to_string(),
                resume_id: Some("id".to_string()),
                resume_all: true,
                ..Default::default()
            },
        ] {
            assert!(matches!(
                validate_claude_request(&req),
                Err(Error::InvalidRequest(_))
            ));
        }
    }

    #[test]
    fn init_becomes_thread_and_turn_started() {
        let mut decoder = ClaudeDecoder::default();
        let events = decoder
            .decode(
                br#"{"type":"system","subtype":"init","session_id":"sess-1"}"#,
                "run-x",
                "",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        assert_eq!(events.len(), 2);
        assert_eq!(events[0].kind, EventKind::ThreadStarted);
        assert_eq!(events[0].thread_id, "sess-1");
        assert_eq!(events[1].kind, EventKind::TurnStarted);
    }

    #[test]
    fn tool_use_and_result_pair_into_items() {
        let mut decoder = ClaudeDecoder::default();
        let started = decoder
            .decode(
                br#"{"type":"assistant","message":{"id":"msg_1","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]},"session_id":"sess-1"}"#,
                "run-x",
                "sess-1",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let item = started[0].item_started().unwrap();
        assert_eq!(item.kind, ItemKind::CommandExecution);
        assert_eq!(item.command, "ls");
        assert_eq!(item.status, "in_progress");

        let completed = decoder
            .decode(
                br#"{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"total 0"}]},"session_id":"sess-1"}"#,
                "run-x",
                "sess-1",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let item = completed[0].item_completed().unwrap();
        assert_eq!(item.id, "t1");
        assert_eq!(item.aggregated_output, "total 0");
        assert_eq!(item.status, "completed");
        assert_eq!(item.exit_code, Some(0));
    }

    #[test]
    fn task_and_todo_tools_map_to_collab_and_plan_kinds() {
        let mut decoder = ClaudeDecoder::default();
        let started = decoder
            .decode(
                br#"{"type":"assistant","message":{"id":"msg_1","content":[{"type":"tool_use","id":"t1","name":"Task","input":{"subagent_type":"explore","prompt":"map the repo"}},{"type":"tool_use","id":"t2","name":"TodoWrite","input":{"todos":[]}}]},"session_id":"sess-1"}"#,
                "run-x",
                "sess-1",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let task = started[0].item_started().unwrap();
        assert_eq!(task.kind, ItemKind::CollabToolCall);
        assert_eq!(task.tool, "Task");
        assert!(task.raw.contains("subagent_type"));
        let todo = started[1].item_started().unwrap();
        assert_eq!(todo.kind, ItemKind::PlanUpdate);
    }

    #[test]
    fn grok_tools_and_results_map_to_shared_items() {
        let mut decoder = ClaudeDecoder::grok();
        let started = decoder
            .decode(
                br#"{"type":"assistant","message":{"id":"msg_1","content":[{"type":"tool_use","id":"cmd","name":"run_terminal_command","input":{"command":"printf hi"}},{"type":"tool_use","id":"edit","name":"search_replace","input":{"target_file":"src/main.rs"}},{"type":"tool_use","id":"sub","name":"spawn_subagent","input":{}},{"type":"tool_use","id":"todo","name":"todo_write","input":{}},{"type":"tool_use","id":"mcp","name":"use_tool","input":{}},{"type":"server_tool_use","id":"web","name":"web_search","input":{}}]},"session_id":"grok-session"}"#,
                "run-x",
                "grok-session",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();

        let items: Vec<&Item> = started
            .iter()
            .map(|event| event.item_started().unwrap())
            .collect();
        assert_eq!(items[0].kind, ItemKind::CommandExecution);
        assert_eq!(items[0].command, "printf hi");
        assert_eq!(items[1].kind, ItemKind::FileChange);
        assert_eq!(items[1].changes[0].path, "src/main.rs");
        assert_eq!(items[2].kind, ItemKind::CollabToolCall);
        assert_eq!(items[3].kind, ItemKind::PlanUpdate);
        assert_eq!(items[4].kind, ItemKind::McpToolCall);
        assert_eq!(items[5].kind, ItemKind::WebSearch);

        let completed = decoder
            .decode(
                br#"{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"cmd","content":"{\"type\":\"Bash\",\"output\":[104,105,10],\"output_for_prompt\":\"exit: 0\\nhi\\n\",\"exit_code\":0}"},{"type":"tool_result","tool_use_id":"sub","content":"{\"task_id\":\"agent-7\",\"output\":[]}"}]},"session_id":"grok-session"}"#,
                "run-x",
                "grok-session",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let command = completed[0].item_completed().unwrap();
        assert_eq!(command.aggregated_output, "hi\n");
        assert_eq!(command.exit_code, Some(0));
        let collab = completed[1].item_completed().unwrap();
        assert_eq!(collab.receiver_thread_ids, ["agent-7"]);
    }

    #[test]
    fn grok_error_uses_errors_array_when_result_is_absent() {
        let mut decoder = ClaudeDecoder::grok();
        let events = decoder
            .decode(
                br#"{"type":"result","subtype":"error_max_turns","is_error":true,"errors":["Reached the maximum number of turns"],"session_id":"grok-session"}"#,
                "run-x",
                "grok-session",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();

        let EventPayload::TurnFailed { error, .. } = &events[0].payload else {
            panic!("expected turn.failed");
        };
        assert_eq!(error.message, "Reached the maximum number of turns");
    }

    #[test]
    fn agent_tool_maps_to_collab_with_receiver_id() {
        // Current Claude Code CLIs call the subagent tool "Agent"; "Task" is
        // the legacy name. This mirrors a real 2.1.x payload.
        let mut decoder = ClaudeDecoder::default();
        let started = decoder
            .decode(
                br#"{"type":"assistant","message":{"id":"msg_1","content":[{"type":"tool_use","id":"toolu_1","name":"Agent","input":{"subagent_type":"Explore","prompt":"reply SUBAGENT_CHILD_OK"}}]},"session_id":"s"}"#,
                "run-x",
                "s",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let item = started[0].item_started().unwrap();
        assert_eq!(item.kind, ItemKind::CollabToolCall);
        assert_eq!(item.tool, "Agent");

        let completed = decoder
            .decode(
                br#"{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_1","content":[{"type":"text","text":"SUBAGENT_CHILD_OK"}]}]},"tool_use_result":{"status":"completed","agentType":"Explore","agentId":"agent-123","resolvedModel":"claude-sonnet-5","totalTokens":12460},"session_id":"s"}"#,
                "run-x",
                "s",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let item = completed[0].item_completed().unwrap();
        assert_eq!(item.kind, ItemKind::CollabToolCall);
        assert_eq!(item.tool, "Agent");
        assert_eq!(item.status, "completed");
        assert_eq!(item.receiver_thread_ids, vec!["agent-123".to_string()]);
        assert_eq!(item.aggregated_output, "SUBAGENT_CHILD_OK");
    }

    #[test]
    fn result_total_tokens_come_from_model_usage_when_present() {
        let mut decoder = ClaudeDecoder::default();
        let events = decoder
            .decode(
                br#"{"type":"result","is_error":false,"result":"ok","session_id":"s","total_cost_usd":0.5,"usage":{"input_tokens":100,"cache_creation_input_tokens":200,"cache_read_input_tokens":300,"output_tokens":50},"modelUsage":{"claude-sonnet-5":{"inputTokens":100,"outputTokens":50,"cacheReadInputTokens":300,"cacheCreationInputTokens":200},"claude-haiku-4-5-20251001":{"inputTokens":8000,"outputTokens":460,"cacheReadInputTokens":3000,"cacheCreationInputTokens":1000}}}"#,
                "run-x",
                "s",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let EventPayload::TurnCompleted { usage } = &events.last().unwrap().payload else {
            panic!("expected turn.completed");
        };
        assert_eq!(usage.input_tokens, 100);
        // The root result.usage sums to 650; the subagent's 12460 tokens only
        // appear in modelUsage, and the full-run total must include them.
        assert_eq!(usage.total_tokens, 650 + 12460);
    }

    #[test]
    fn bash_failure_extracts_exit_code() {
        let mut decoder = ClaudeDecoder::default();
        decoder
            .decode(
                br#"{"type":"assistant","message":{"id":"msg_1","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"sh -c 'exit 7'"}}]}}"#,
                "run-x",
                "",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let completed = decoder
            .decode(
                br#"{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"Exit code 7","is_error":true}]},"tool_use_result":"Error: Exit code 7"}"#,
                "run-x",
                "",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();

        let item = completed[0].item_completed().unwrap();
        assert_eq!(item.status, "failed");
        assert_eq!(item.exit_code, Some(7));
    }

    #[test]
    fn write_tool_becomes_file_change() {
        let mut decoder = ClaudeDecoder::default();
        let events = decoder
            .decode(
                br#"{"type":"assistant","message":{"id":"m","content":[{"type":"tool_use","id":"t2","name":"Write","input":{"file_path":"/tmp/a.txt","content":"x"}}]}}"#,
                "run-x",
                "",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let item = events[0].item_started().unwrap();
        assert_eq!(item.kind, ItemKind::FileChange);
        assert_eq!(item.changes[0].path, "/tmp/a.txt");
        assert_eq!(item.changes[0].kind, "add");
    }

    #[test]
    fn error_result_becomes_turn_failed() {
        let mut decoder = ClaudeDecoder::default();
        let events = decoder
            .decode(
                br#"{"type":"result","subtype":"success","is_error":true,"result":"model gone","session_id":"s","total_cost_usd":0.02,"usage":{"input_tokens":3,"cache_creation_input_tokens":5,"cache_read_input_tokens":7,"output_tokens":11}}"#,
                "run-x",
                "s",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        assert_eq!(events.len(), 1);
        match &events[0].payload {
            EventPayload::TurnFailed { error, usage } => {
                assert_eq!(error.message, "model gone");
                assert_eq!(usage.total_tokens, 26);
                assert_eq!(usage.total_cost_usd, 0.02);
            }
            other => panic!("unexpected payload: {other:?}"),
        }
    }

    #[test]
    fn result_synthesizes_final_message_and_usage() {
        let mut decoder = ClaudeDecoder::default();
        let events = decoder
            .decode(
                br#"{"type":"result","subtype":"success","is_error":false,"result":"{\"a\":1}","session_id":"s","total_cost_usd":0.25,"usage":{"input_tokens":9,"cache_creation_input_tokens":11,"cache_read_input_tokens":40,"output_tokens":7},"modelUsage":{"claude-sonnet":{"inputTokens":9,"outputTokens":7,"cacheReadInputTokens":40,"cacheCreationInputTokens":11,"webSearchRequests":2,"costUSD":0.25,"contextWindow":200000,"maxOutputTokens":64000}}}"#,
                "run-x",
                "s",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        assert_eq!(events.len(), 2);
        let item = events[0].item_completed().unwrap();
        assert_eq!(item.kind, ItemKind::AgentMessage);
        assert_eq!(item.text, r#"{"a":1}"#);
        match &events[1].payload {
            EventPayload::TurnCompleted { usage } => {
                assert_eq!(usage.input_tokens, 9);
                assert_eq!(usage.cache_creation_input_tokens, 11);
                assert_eq!(usage.cached_input_tokens, 40);
                assert_eq!(usage.output_tokens, 7);
                assert_eq!(usage.total_tokens, 67);
                assert_eq!(usage.total_cost_usd, 0.25);
                let model = &usage.model_usage["claude-sonnet"];
                assert_eq!(model.input_tokens, 9);
                assert_eq!(model.output_tokens, 7);
                assert_eq!(model.cache_read_input_tokens, 40);
                assert_eq!(model.cache_creation_input_tokens, 11);
                assert_eq!(model.web_search_requests, 2);
                assert_eq!(model.cost_usd, 0.25);
                assert_eq!(model.context_window, 200_000);
                assert_eq!(model.max_output_tokens, 64_000);
            }
            other => panic!("unexpected payload: {other:?}"),
        }
    }

    #[test]
    fn assistant_block_ids_are_unique_across_streamed_chunks() {
        let mut decoder = ClaudeDecoder::default();
        let thinking = decoder
            .decode(
                br#"{"type":"assistant","message":{"id":"msg_1","content":[{"type":"thinking","thinking":"hmm"}]}}"#,
                "run-x",
                "",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let text = decoder
            .decode(
                br#"{"type":"assistant","message":{"id":"msg_1","content":[{"type":"text","text":"Done."}]}}"#,
                "run-x",
                "",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();

        assert_eq!(thinking[0].item_completed().unwrap().id, "msg_1_0");
        assert_eq!(text[0].item_completed().unwrap().id, "msg_1_1");
    }

    #[test]
    fn duplicate_result_text_is_not_reemitted() {
        let mut decoder = ClaudeDecoder::default();
        decoder
            .decode(
                br#"{"type":"assistant","message":{"id":"m","content":[{"type":"text","text":"Done."}]}}"#,
                "run-x",
                "",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        let events = decoder
            .decode(
                br#"{"type":"result","subtype":"success","is_error":false,"result":"Done.","usage":{"input_tokens":1,"output_tokens":1}}"#,
                "run-x",
                "",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        assert_eq!(events.len(), 1);
        assert_eq!(events[0].kind, EventKind::TurnCompleted);
    }

    #[test]
    fn result_text_history_by_parent() {
        let mut decoder = ClaudeDecoder::default();
        for (line, expected) in [
            (
                r#"{"type":"assistant","message":{"content":[{"type":"text","text":"older"}]}}"#,
                1,
            ),
            (
                r#"{"type":"assistant","message":{"content":[{"type":"text","text":"latest"}]}}"#,
                1,
            ),
            (r#"{"type":"result","result":"older"}"#, 0),
            (r#"{"type":"result","result":"new"}"#, 1),
            (r#"{"type":"result","result":"new"}"#, 0),
            (
                r#"{"type":"result","result":"new","parent_tool_use_id":"child"}"#,
                1,
            ),
            (
                r#"{"type":"result","result":"new","parent_tool_use_id":"child"}"#,
                0,
            ),
            (
                r#"{"type":"assistant","message":{"content":[{"type":"text","text":"child only"}]},"parent_tool_use_id":"child"}"#,
                1,
            ),
            (r#"{"type":"result","result":"child only"}"#, 1),
        ] {
            let events = decoder
                .decode(line.as_bytes(), "run", "", SystemTime::UNIX_EPOCH)
                .unwrap();
            assert_eq!(
                events
                    .iter()
                    .filter(|ev| ev.item_completed().is_some())
                    .count(),
                expected,
                "{line}"
            );
        }
    }

    #[test]
    fn result_failure_reasons() {
        let mut decoder = ClaudeDecoder::default();
        for (line, failed, reason) in [
            (
                r#"{"type":"result","is_error":false,"subtype":"success","terminal_reason":"completed"}"#,
                false,
                "",
            ),
            (
                r#"{"type":"result","is_error":true,"subtype":"success"}"#,
                true,
                "",
            ),
            (
                r#"{"type":"result","is_error":true,"subtype":"error_max_turns","terminal_reason":"","startup_failure_reason":""}"#,
                true,
                "error_max_turns",
            ),
            (
                r#"{"type":"result","is_error":true,"subtype":"error_during_execution","startup_failure_reason":"","terminal_reason":"max_turns"}"#,
                true,
                "max_turns",
            ),
            (
                r#"{"type":"result","is_error":true,"subtype":"error_during_execution","startup_failure_reason":"resume_target_not_found","terminal_reason":"other"}"#,
                true,
                "resume_target_not_found",
            ),
        ] {
            let events = decoder
                .decode(line.as_bytes(), "run", "", SystemTime::UNIX_EPOCH)
                .unwrap();
            assert_eq!(events.len(), 1);
            assert_eq!(events[0].kind == EventKind::TurnFailed, failed);
            assert_eq!(events[0].failure_reason, reason, "{line}");
        }
    }

    #[test]
    fn unknown_events_pass_through() {
        let mut decoder = ClaudeDecoder::default();
        let events = decoder
            .decode(
                br#"{"type":"rate_limit_event","session_id":"s"}"#,
                "run-x",
                "",
                SystemTime::UNIX_EPOCH,
            )
            .unwrap();
        assert_eq!(events.len(), 1);
        assert_eq!(
            events[0].kind,
            EventKind::Other("rate_limit_event".to_string())
        );
        assert_eq!(events[0].thread_id, "s");
    }
}
