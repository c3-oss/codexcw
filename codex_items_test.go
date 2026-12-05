package codexcw

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCodexStreamProjections(t *testing.T) {
	capture, err := os.ReadFile("crates/codexcw/tests/fixtures/streams/codex.jsonl")
	require.NoError(t, err)
	var events []Event
	for _, line := range strings.Split(strings.TrimSpace(string(capture)), "\n") {
		event, decodeErr := decodeEvent([]byte(line), "run", "", time.Now())
		require.NoError(t, decodeErr)
		assert.Equal(t, line, string(event.Raw))
		events = append(events, event)
	}
	assert.Equal(t, []TodoStep{{Text: "Find source", Completed: true}}, events[3].ItemUpdated.Item.Todos)
	assert.Nil(t, events[4].ItemStarted.Item.WebSearch.Results)
	search := events[5].ItemCompleted.Item.WebSearch
	assert.Equal(t, "search", search.Action.Type)
	assert.Equal(t, "Example", search.Results[0].Title)
	assert.Contains(t, string(search.Results[1].Raw), "unavailable")
	assert.NotNil(t, events[6].ItemCompleted.Item.WebSearch.Results)
	assert.Empty(t, events[6].ItemCompleted.Item.WebSearch.Results)
	mcp := events[7].ItemCompleted.Item.MCP
	assert.Equal(t, "probe", mcp.Server)
	assert.JSONEq(t, `{"color":"GOLD"}`, string(mcp.Result.StructuredContent))
	assert.Equal(t, "approval required", events[8].ItemCompleted.Item.MCP.Error)
	assert.Equal(t, "final_answer", events[10].ItemCompleted.Item.Phase)
	assert.Equal(t, int64(3), events[12].TurnCompleted.Usage.CacheCreationInputTokens)
	assert.Equal(t, int64(25), events[12].TurnCompleted.Usage.TotalTokens)
}

func TestCodexForkArgsAndValidation(t *testing.T) {
	runner := New()
	args, _, _, err := runner.prepare(Request{ForkID: "parent", Prompt: "go"})
	require.NoError(t, err)
	assert.Equal(t, []string{"exec", "fork"}, args[:2])
	assert.Equal(t, []string{"parent", "-"}, args[len(args)-2:])
	assert.Contains(t, args, `sandbox_mode="read-only"`)
	assert.NotContains(t, args, "--color")
	for _, req := range []Request{{ForkID: "p", ResumeID: "r"}, {ForkID: "p", ResumeLast: true}, {ForkID: "p", ResumeAll: true}, {ForkID: "p", Dir: "."}, {IncludePartialMessages: true}} {
		req.Prompt = "x"
		_, _, _, err := runner.prepare(req)
		assert.ErrorIs(t, err, ErrInvalidRequest)
	}
}

func TestCodexUsagePresence(t *testing.T) {
	for _, tc := range []struct {
		line     string
		reported bool
	}{
		{`{"type":"turn.failed","error":{"message":"boom"}}`, false},
		{`{"type":"turn.completed","usage":null}`, false},
		{`{"type":"turn.completed","usage":{}}`, true},
	} {
		event, err := decodeEvent([]byte(tc.line), "run", "", time.Now())
		require.NoError(t, err)
		assert.Equal(t, tc.reported, event.SessionUsage != nil)
	}
}

func TestCodexOptionalMCPJSON(t *testing.T) {
	fake := writeFakeCodex(t, `cat >/dev/null
cat <<'JSONL'
{"type":"item.completed","item":{"type":"mcp_tool_call","arguments":null,"result":{"structured_content":null,"_meta":null}}}
{"type":"item.completed","item":{"type":"mcp_tool_call","result":{}}}
{"type":"item.completed","item":{"type":"mcp_tool_call","arguments":[],"result":{"structured_content":false,"_meta":{}}}}
JSONL`)
	result, err := New(WithExecutable(fake)).Run(t.Context(), Request{Prompt: "decode"})
	require.NoError(t, err)
	require.Len(t, result.Events, 3)
	for _, event := range result.Events[:2] {
		mcp := event.ItemCompleted.Item.MCP
		assert.Nil(t, mcp.Arguments)
		assert.Nil(t, mcp.Result.StructuredContent)
		assert.Nil(t, mcp.Result.Meta)
	}
	assert.Contains(t, string(result.Events[0].ItemCompleted.Item.Raw), `"structured_content":null`)
	mcp := result.Events[2].ItemCompleted.Item.MCP
	assert.JSONEq(t, "[]", string(mcp.Arguments))
	assert.JSONEq(t, "false", string(mcp.Result.StructuredContent))
	assert.JSONEq(t, "{}", string(mcp.Result.Meta))
}
