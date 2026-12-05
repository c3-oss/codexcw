using System.Text.Json;

namespace C3OSS.Codexcw;

/// <summary>Describes a Codex web search and its optional result set.</summary>
/// <param name="Query">Search query reported on the item.</param>
/// <param name="Action">Operation requested by the model.</param>
/// <param name="Results">Results, or null when omitted by the provider.</param>
public sealed record WebSearch(string Query, WebSearchAction? Action, IReadOnlyList<WebSearchResult>? Results);

/// <summary>Describes a search, page open, find-in-page or future action.</summary>
/// <param name="Type">Wire action type.</param>
/// <param name="Query">Single search query.</param>
/// <param name="Queries">Multiple search queries.</param>
/// <param name="Url">Address of the target page.</param>
/// <param name="Pattern">Text sought in the page.</param>
public sealed record WebSearchAction(string Type, string? Query, IReadOnlyList<string> Queries, string? Url, string? Pattern);

/// <summary>A provider-specific result with its original JSON value.</summary>
/// <param name="Type">Wire result type.</param>
/// <param name="Title">Source title.</param>
/// <param name="Url">Source address.</param>
/// <param name="Domain">Source domain.</param>
/// <param name="Snippet">Text excerpt.</param>
/// <param name="RefId">Provider reference.</param>
/// <param name="Raw">Full provider-specific JSON value.</param>
public sealed record WebSearchResult(string? Type, string? Title, string? Url, string? Domain, string? Snippet, string? RefId, JsonElement Raw);

/// <summary>A Codex MCP invocation.</summary>
/// <param name="Server">Configured server name.</param>
/// <param name="Tool">Name of the called tool.</param>
/// <param name="Arguments">Tool-specific input JSON.</param>
/// <param name="Result">Returned tool data.</param>
/// <param name="Error">Error message provided by an unsuccessful call.</param>
public sealed record McpCall(string Server, string Tool, JsonElement? Arguments, McpResult? Result, string? Error);

/// <summary>Data returned by an MCP tool.</summary>
/// <param name="Content">Provider-specific content blocks.</param>
/// <param name="StructuredContent">Optional structured response.</param>
/// <param name="Meta">Optional MCP metadata.</param>
public sealed record McpResult(IReadOnlyList<JsonElement> Content, JsonElement? StructuredContent, JsonElement? Meta);

/// <summary>One task in a Codex plan snapshot.</summary>
/// <param name="Text">Task description.</param>
/// <param name="Completed">Whether the task is complete.</param>
public sealed record TodoStep(string Text, bool Completed);
