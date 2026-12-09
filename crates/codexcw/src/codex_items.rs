//! Structured details from Codex JSONL items.

use serde::Deserialize;
use serde_json::Value;

/// A web search invocation and its optional result set.
#[derive(Clone, Debug, Default, Deserialize, PartialEq, Eq)]
#[serde(default)]
pub struct WebSearch {
    /// Search query reported on the item.
    pub query: String,
    /// Operation requested by the model.
    pub action: Option<WebSearchAction>,
    /// Results when supplied by the provider, including an explicit empty list.
    pub results: Option<Vec<WebSearchResult>>,
}

/// A search, page open, find-in-page or future action.
#[derive(Clone, Debug, Default, Deserialize, PartialEq, Eq)]
#[serde(default)]
pub struct WebSearchAction {
    /// Wire action type.
    #[serde(rename = "type")]
    pub kind: String,
    /// Single search query.
    pub query: Option<String>,
    /// Multiple search queries.
    #[serde(deserialize_with = "nullable_list")]
    pub queries: Vec<String>,
    /// Address for page operations.
    pub url: Option<String>,
    /// Text sought in a page.
    pub pattern: Option<String>,
}

pub(crate) fn nullable_list<'de, D, T>(de: D) -> Result<Vec<T>, D::Error>
where
    D: serde::Deserializer<'de>,
    T: Deserialize<'de>,
{
    Ok(Option::<Vec<T>>::deserialize(de)?.unwrap_or_default())
}

/// A structured search result. Unknown and non-object results retain their JSON value.
#[derive(Clone, Debug, Deserialize, PartialEq, Eq)]
#[serde(from = "Value")]
pub struct WebSearchResult {
    /// Wire result type.
    pub kind: Option<String>,
    /// Source title.
    pub title: Option<String>,
    /// Source URL.
    pub url: Option<String>,
    /// Source domain.
    pub domain: Option<String>,
    /// Text excerpt.
    pub snippet: Option<String>,
    /// Source reference identifier.
    pub ref_id: Option<String>,
    /// Full result, including provider-specific data.
    pub raw: Value,
}

impl From<Value> for WebSearchResult {
    fn from(raw: Value) -> Self {
        let field = |name: &str| raw.get(name).and_then(Value::as_str).map(str::to_owned);
        Self {
            kind: field("type"),
            title: field("title"),
            url: field("url"),
            domain: field("domain"),
            snippet: field("snippet"),
            ref_id: field("ref_id"),
            raw,
        }
    }
}

/// A Codex MCP tool invocation.
#[derive(Clone, Debug, Default, Deserialize, PartialEq, Eq)]
#[serde(default)]
pub struct McpCall {
    /// Name of the configured server.
    pub server: String,
    /// Name of the called tool.
    pub tool: String,
    /// Tool-specific input.
    pub arguments: Option<Value>,
    /// Returned tool data.
    pub result: Option<McpResult>,
    /// Error message supplied by a failed call.
    #[serde(deserialize_with = "mcp_error_message")]
    pub error: Option<String>,
}

fn mcp_error_message<'de, D: serde::Deserializer<'de>>(de: D) -> Result<Option<String>, D::Error> {
    #[derive(Deserialize)]
    struct McpError {
        message: Option<String>,
    }

    Ok(Option::<McpError>::deserialize(de)?.and_then(|error| error.message))
}

/// A successful MCP response.
#[derive(Clone, Debug, Default, Deserialize, PartialEq, Eq)]
#[serde(default)]
pub struct McpResult {
    /// Tool content blocks with provider-specific JSON shapes.
    #[serde(deserialize_with = "nullable_list")]
    pub content: Vec<Value>,
    /// Optional structured response.
    pub structured_content: Option<Value>,
    /// Optional MCP metadata.
    #[serde(rename = "_meta")]
    pub meta: Option<Value>,
}

/// One task in a Codex checklist snapshot.
#[derive(Clone, Debug, Default, Deserialize, PartialEq, Eq)]
#[serde(default)]
pub struct TodoStep {
    /// Description of the task.
    pub text: String,
    /// Whether the task has completed.
    pub completed: bool,
}
