package codexcw

import (
	"encoding/json"
	"errors"
)

// WebSearch describes a Codex web search and its available results.
type WebSearch struct {
	// Query is the search query reported on the item.
	Query string `json:"query"`
	// Action is the search or page operation.
	Action *WebSearchAction `json:"action"`
	// Results is nil when the agent omits results, and empty for an empty result set.
	Results []WebSearchResult `json:"results"`
}

// WebSearchAction describes the operation requested by the model.
type WebSearchAction struct {
	// Type is the wire action type.
	Type string `json:"type"`
	// Query is a single search query.
	Query string `json:"query"`
	// Queries holds multiple search queries when available.
	Queries []string `json:"queries"`
	// URL is the target of a page operation.
	URL string `json:"url"`
	// Pattern is the text sought within a page.
	Pattern string `json:"pattern"`
}

// WebSearchResult is a typed projection of one result. Raw preserves any result shape.
type WebSearchResult struct {
	// Type is the result type.
	Type string `json:"type"`
	// Title is the source title.
	Title string `json:"title"`
	// URL is the source address.
	URL string `json:"url"`
	// Domain identifies the source website.
	Domain string `json:"domain"`
	// Snippet is the returned excerpt.
	Snippet string `json:"snippet"`
	// RefID is the provider's source reference.
	RefID string `json:"ref_id"`
	// Raw is the provider's complete JSON result.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON preserves arbitrary provider results alongside recognized text fields.
func (result *WebSearchResult) UnmarshalJSON(data []byte) error {
	type fields WebSearchResult
	var parsed fields
	// The upstream allows arbitrary JSON here, including non-object error results.
	if err := json.Unmarshal(data, &parsed); err != nil {
		var shape *json.UnmarshalTypeError
		if !errors.As(err, &shape) {
			return err
		}
	}
	*result = WebSearchResult(parsed)
	result.Raw = append(json.RawMessage(nil), data...)
	return nil
}

// MCPCall describes a Codex MCP tool invocation.
type MCPCall struct {
	// Server is the configured MCP server name.
	Server string `json:"server"`
	// Tool is the name of the called tool.
	Tool string `json:"tool"`
	// Arguments is the tool-specific input JSON.
	Arguments json.RawMessage `json:"arguments"`
	// Result is the tool response when available.
	Result *MCPResult `json:"result"`
	// Error describes an unsuccessful tool invocation.
	Error string `json:"-"`
}

// MCPResult contains the data returned by an MCP tool.
type MCPResult struct {
	// Content holds tool-defined MCP content blocks.
	Content []json.RawMessage `json:"content"`
	// StructuredContent is the optional structured response.
	StructuredContent json.RawMessage `json:"structured_content"`
	// Meta holds optional MCP response metadata.
	Meta json.RawMessage `json:"_meta"`
}

// TodoStep is one task in a Codex plan snapshot.
type TodoStep struct {
	// Text is the task description.
	Text string `json:"text"`
	// Completed indicates that the task has finished.
	Completed bool `json:"completed"`
}
