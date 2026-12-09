package codexcw

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaudeRunNormalizesEvents(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	stdinFile := filepath.Join(t.TempDir(), "stdin.txt")
	fake := writeFakeCodex(t, `
record_args "$@"
cat > "$CODEXCW_STDIN_FILE"
printf '%s\n' '{"type":"system","subtype":"init","cwd":"/work","session_id":"sess-1","model":"claude-haiku-4-5"}'
printf '%s\n' '{"type":"assistant","message":{"id":"msg_1","role":"assistant","content":[{"type":"thinking","thinking":"pondering"}]},"session_id":"sess-1"}'
printf '%s\n' '{"type":"assistant","message":{"id":"msg_1","role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Write","input":{"file_path":"/work/hello.txt","content":"hello"}}]},"session_id":"sess-1"}'
printf '%s\n' '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed"},"session_id":"sess-1"}'
printf '%s\n' '{"type":"user","message":{"role":"user","content":[{"tool_use_id":"toolu_1","type":"tool_result","content":"File created successfully"}]},"session_id":"sess-1","tool_use_result":{"type":"create","filePath":"/work/hello.txt"}}'
printf '%s\n' '{"type":"assistant","message":{"id":"msg_2","role":"assistant","content":[{"type":"text","text":"Done."}]},"session_id":"sess-1"}'
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"num_turns":2,"result":"Done.","session_id":"sess-1","total_cost_usd":0.17833875,"usage":{"input_tokens":18,"cache_creation_input_tokens":3750,"cache_read_input_tokens":45921,"output_tokens":380},"modelUsage":{"claude-haiku-4-5-20251001":{"inputTokens":18,"outputTokens":380,"cacheReadInputTokens":45921,"cacheCreationInputTokens":3750,"webSearchRequests":2,"costUSD":0.17833875,"contextWindow":200000,"maxOutputTokens":64000}}}'
`)

	runner := New(
		WithAgent(AgentClaude),
		WithExecutable(fake),
		WithEnv("CODEXCW_ARGS_FILE="+argsFile, "CODEXCW_STDIN_FILE="+stdinFile),
	)

	result, err := runner.Run(context.Background(), Request{Prompt: "create hello.txt", Model: ClaudeModelHaiku})
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Equal(t, "sess-1", result.ThreadID)
	assert.Equal(t, "Done.", result.FinalMessage)
	assert.Equal(t, int64(18), result.Usage.InputTokens)
	assert.Equal(t, int64(45921), result.Usage.CachedInputTokens)
	assert.Equal(t, int64(3750), result.Usage.CacheCreationInputTokens)
	assert.Equal(t, int64(380), result.Usage.OutputTokens)
	assert.Equal(t, int64(50069), result.Usage.TotalTokens)
	assert.InDelta(t, 0.17833875, result.Usage.TotalCostUSD, 0.00000001)
	require.Contains(t, result.Usage.ModelUsage, "claude-haiku-4-5-20251001")
	modelUsage := result.Usage.ModelUsage["claude-haiku-4-5-20251001"]
	assert.Equal(t, int64(18), modelUsage.InputTokens)
	assert.Equal(t, int64(380), modelUsage.OutputTokens)
	assert.Equal(t, int64(45921), modelUsage.CacheReadInputTokens)
	assert.Equal(t, int64(3750), modelUsage.CacheCreationInputTokens)
	assert.Equal(t, int64(2), modelUsage.WebSearchRequests)
	assert.InDelta(t, 0.17833875, modelUsage.CostUSD, 0.00000001)
	assert.Equal(t, int64(200000), modelUsage.ContextWindow)
	assert.Equal(t, int64(64000), modelUsage.MaxOutputTokens)

	types := make([]EventType, 0, len(result.Events))
	for _, event := range result.Events {
		types = append(types, event.Type)
		assert.Equal(t, "sess-1", event.ThreadID)
		assert.NotEmpty(t, event.Raw)
	}
	assert.Equal(t, []EventType{
		EventThreadStarted,
		EventTurnStarted,
		EventItemCompleted,
		EventItemStarted,
		EventType("rate_limit_event"),
		EventItemCompleted,
		EventItemCompleted,
		EventTurnCompleted,
	}, types)

	reasoning := result.Events[2].ItemCompleted.Item
	assert.Equal(t, ItemReasoning, reasoning.Type)
	assert.Equal(t, "pondering", reasoning.Text)

	started := result.Events[3].ItemStarted.Item
	assert.Equal(t, ItemFileChange, started.Type)
	assert.Equal(t, "toolu_1", started.ID)
	assert.Equal(t, "in_progress", started.Status)
	require.Len(t, started.Changes, 1)
	assert.Equal(t, "/work/hello.txt", started.Changes[0].Path)

	completed := result.Events[5].ItemCompleted.Item
	assert.Equal(t, ItemFileChange, completed.Type)
	assert.Equal(t, "toolu_1", completed.ID)
	assert.Equal(t, "completed", completed.Status)
	assert.Equal(t, "File created successfully", completed.AggregatedOutput)
	require.Len(t, completed.Changes, 1)
	assert.Equal(t, "add", completed.Changes[0].Kind)

	message := result.Events[6].ItemCompleted.Item
	assert.Equal(t, ItemAgentMessage, message.Type)
	assert.Equal(t, "Done.", message.Text)

	stdinBytes, err := os.ReadFile(stdinFile)
	require.NoError(t, err)
	assert.Equal(t, "create hello.txt", string(stdinBytes))

	args := readArgs(t, argsFile)
	assert.Equal(t, "-p", args[0])
	assert.Contains(t, args, "--output-format")
	assert.Contains(t, args, "stream-json")
	assert.Contains(t, args, "--verbose")
	assert.Contains(t, args, "--model")
	assert.Contains(t, args, "haiku")
	assert.Contains(t, args, "--no-session-persistence")
}

func TestClaudeErrorResultReturnsClaudeError(t *testing.T) {
	fake := writeFakeCodex(t, `
record_args "$@"
cat >/dev/null
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-err"}'
printf '%s\n' '{"type":"result","subtype":"success","is_error":true,"result":"There is an issue with the selected model","session_id":"sess-err","total_cost_usd":0.02,"usage":{"input_tokens":3,"cache_creation_input_tokens":5,"cache_read_input_tokens":7,"output_tokens":11},"modelUsage":{"claude-haiku":{"inputTokens":3,"outputTokens":11,"cacheReadInputTokens":7,"cacheCreationInputTokens":5,"costUSD":0.02}}}'
exit 1
`)

	result, err := New(WithAgent(AgentClaude), WithExecutable(fake)).
		Run(context.Background(), Request{Prompt: "hi", Model: "totally-bogus-model"})
	require.Error(t, err)
	require.NotNil(t, result)

	var claudeErr *ClaudeError
	require.True(t, errors.As(err, &claudeErr))
	assert.Contains(t, claudeErr.Error(), "claude turn failed")
	assert.Contains(t, claudeErr.Error(), "issue with the selected model")
	require.NotNil(t, claudeErr.Event.TurnFailed)
	assert.Equal(t, int64(26), result.Usage.TotalTokens)
	assert.Equal(t, 0.02, result.Usage.TotalCostUSD)
	assert.Contains(t, result.Usage.ModelUsage, "claude-haiku")

	var codexErr *CodexError
	assert.False(t, errors.As(err, &codexErr))
}

func TestClaudeStructuredOutputBecomesFinalMessage(t *testing.T) {
	fake := writeFakeCodex(t, `
record_args "$@"
cat >/dev/null
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-schema"}'
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"{\"name\":\"Ada\"}","structured_output":{"name":"Ada"},"session_id":"sess-schema","usage":{"input_tokens":9,"output_tokens":205}}'
`)

	result, err := New(WithAgent(AgentClaude), WithExecutable(fake)).Run(
		context.Background(),
		Request{Prompt: "who?", OutputSchema: []byte(`{"type":"object"}`)},
	)
	require.NoError(t, err)
	assert.Equal(t, `{"name":"Ada"}`, result.FinalMessage)

	synthetic := result.Events[len(result.Events)-2]
	require.NotNil(t, synthetic.ItemCompleted)
	assert.Equal(t, ItemAgentMessage, synthetic.ItemCompleted.Item.Type)
}

func TestClaudeToolKindMapping(t *testing.T) {
	fake := writeFakeCodex(t, `
record_args "$@"
cat >/dev/null
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-tools"}'
printf '%s\n' '{"type":"assistant","message":{"id":"msg_1","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls -la"}},{"type":"tool_use","id":"t2","name":"mcp__github__get_issue","input":{}},{"type":"tool_use","id":"t3","name":"WebSearch","input":{}},{"type":"tool_use","id":"t4","name":"Read","input":{}},{"type":"tool_use","id":"t5","name":"Bash","input":{"command":"printf ok"}},{"type":"tool_use","id":"t6","name":"Task","input":{"subagent_type":"explore","prompt":"map the repo"}},{"type":"tool_use","id":"t7","name":"TodoWrite","input":{"todos":[]}}]},"session_id":"sess-tools"}'
printf '%s\n' '{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"Exit code 7","is_error":true}]},"session_id":"sess-tools","tool_use_result":"Error: Exit code 7"}'
printf '%s\n' '{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t5","content":"ok","is_error":false}]},"session_id":"sess-tools","tool_use_result":"ok"}'
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"sess-tools","usage":{"input_tokens":1,"output_tokens":1}}'
`)

	result, err := New(WithAgent(AgentClaude), WithExecutable(fake)).
		Run(context.Background(), Request{Prompt: "tools"})
	require.NoError(t, err)

	kinds := map[string]ItemType{}
	for _, event := range result.Events {
		if event.ItemStarted != nil {
			kinds[event.ItemStarted.Item.ID] = event.ItemStarted.Item.Type
		}
	}
	assert.Equal(t, ItemCommandExecution, kinds["t1"])
	assert.Equal(t, ItemMCPToolCall, kinds["t2"])
	assert.Equal(t, ItemWebSearch, kinds["t3"])
	assert.Equal(t, ItemToolCall, kinds["t4"])
	assert.Equal(t, ItemCommandExecution, kinds["t5"])
	assert.Equal(t, ItemCollabToolCall, kinds["t6"])
	assert.Equal(t, ItemPlanUpdate, kinds["t7"])

	for _, event := range result.Events {
		if event.ItemCompleted == nil {
			continue
		}
		switch event.ItemCompleted.Item.ID {
		case "t1":
			assert.Equal(t, "ls -la", event.ItemCompleted.Item.Command)
			assert.Equal(t, "Exit code 7", event.ItemCompleted.Item.AggregatedOutput)
			assert.Equal(t, "failed", event.ItemCompleted.Item.Status)
			require.NotNil(t, event.ItemCompleted.Item.ExitCode)
			assert.Equal(t, 7, *event.ItemCompleted.Item.ExitCode)
		case "t5":
			assert.Equal(t, "printf ok", event.ItemCompleted.Item.Command)
			assert.Equal(t, "ok", event.ItemCompleted.Item.AggregatedOutput)
			assert.Equal(t, "completed", event.ItemCompleted.Item.Status)
			require.NotNil(t, event.ItemCompleted.Item.ExitCode)
			assert.Equal(t, 0, *event.ItemCompleted.Item.ExitCode)
		}
	}
}

func TestClaudeAssistantChunksHaveUniqueSyntheticIDs(t *testing.T) {
	decoder := newClaudeEventDecoder()
	now := time.Now()

	first, err := decoder.decode(
		[]byte(`{"type":"assistant","message":{"id":"msg_same","content":[{"type":"thinking","thinking":"pondering"}]},"session_id":"sess"}`),
		"run",
		"sess",
		now,
	)
	require.NoError(t, err)
	second, err := decoder.decode(
		[]byte(`{"type":"assistant","message":{"id":"msg_same","content":[{"type":"text","text":"answer"}]},"session_id":"sess"}`),
		"run",
		"sess",
		now,
	)
	require.NoError(t, err)

	firstID := first[0].ItemCompleted.Item.ID
	secondID := second[0].ItemCompleted.Item.ID
	assert.Equal(t, "msg_same_0", firstID)
	assert.Equal(t, "msg_same_1", secondID)
	assert.NotEqual(t, firstID, secondID)
}

func TestClaudePrepareBuildsAdvancedArgs(t *testing.T) {
	runner := New(WithAgent(AgentClaude))
	req := Request{
		Prompt:                   "prompt",
		Stdin:                    strings.NewReader("extra"),
		Dir:                      "/work",
		AddDirs:                  []string{"/other"},
		Model:                    ClaudeModelOpus,
		Effort:                   "max",
		PermissionMode:           PermissionAcceptEdits,
		AllowedTools:             []string{"Bash(git *)", "Edit"},
		DisallowedTools:          []string{"WebSearch"},
		OutputSchema:             []byte(`{"type":"object"}`),
		DangerouslyBypassSandbox: true,
		Persistent:               true,
	}

	args, stdin, cleanup, err := runner.prepare(req)
	require.NoError(t, err)
	require.Nil(t, cleanup)

	data, err := io.ReadAll(stdin)
	require.NoError(t, err)
	assert.Equal(t, "prompt\n\n<stdin>\nextra\n</stdin>\n", string(data))

	for _, want := range []string{
		"-p", "--output-format", "stream-json", "--verbose",
		"--model", "opus", "--effort", "max", "--permission-mode", "acceptEdits",
		"--allowed-tools", "Bash(git *)", "Edit", "--disallowed-tools", "WebSearch",
		"--dangerously-skip-permissions", "--add-dir", "/other",
		"--json-schema", `{"type":"object"}`,
	} {
		assert.Contains(t, args, want)
	}
	assert.NotContains(t, args, "--no-session-persistence")
	assert.NotContains(t, args, "-C")
}

func TestClaudePermissionModeConstants(t *testing.T) {
	assert.Equal(t, PermissionMode("auto"), PermissionAuto)
	assert.Equal(t, PermissionMode("manual"), PermissionManual)
}

func TestClaudeModelAliases(t *testing.T) {
	assert.Equal(t, "haiku", ClaudeModelHaiku)
	assert.Equal(t, "sonnet", ClaudeModelSonnet)
	assert.Equal(t, "opus", ClaudeModelOpus)
	assert.Equal(t, "fable", ClaudeModelFable)
}

func TestUnknownAgentIsRejectedBeforeStartingAProcess(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "started")
	fake := writeFakeCodex(t, `touch "$CODEXCW_STARTED_FILE"`)

	_, err := New(
		WithAgent(Agent("unknown")),
		WithExecutable(fake),
		WithEnv("CODEXCW_STARTED_FILE="+marker),
	).Run(context.Background(), Request{Prompt: "hello"})

	require.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidRequest)
	assert.Contains(t, err.Error(), "unknown agent")
	assert.NoFileExists(t, marker)
}

func TestClaudeSharedErrorsUseAgentName(t *testing.T) {
	cause := errors.New("stop")
	tests := []error{
		&ExitError{Code: 7},
		&DecodeError{Line: 2, Err: cause},
		&HandlerError{Err: cause},
		&GroupError{
			Results: []GroupResult{{Err: cause}},
		},
	}
	for _, err := range tests {
		assert.Contains(t, err.Error(), "agent")
		assert.NotContains(t, err.Error(), "codex")
	}
}

func TestClaudePrepareResumeArgs(t *testing.T) {
	runner := New(WithAgent(AgentClaude))

	args, _, _, err := runner.prepare(Request{Prompt: "go on", ResumeID: "sess-9", Persistent: true})
	require.NoError(t, err)
	resumeIndex := indexOf(args, "--resume")
	require.NotEqual(t, -1, resumeIndex)
	assert.Equal(t, "sess-9", args[resumeIndex+1])

	args, _, _, err = runner.prepare(Request{Prompt: "go on", ResumeLast: true, Persistent: true})
	require.NoError(t, err)
	assert.Contains(t, args, "--continue")
}

func TestClaudePrepareReadsSchemaPath(t *testing.T) {
	schemaPath := filepath.Join(t.TempDir(), "schema.json")
	require.NoError(t, os.WriteFile(schemaPath, []byte(`{"type":"object"}`), 0o600))

	args, _, _, err := New(WithAgent(AgentClaude)).prepare(Request{Prompt: "x", OutputSchemaPath: schemaPath})
	require.NoError(t, err)
	schemaIndex := indexOf(args, "--json-schema")
	require.NotEqual(t, -1, schemaIndex)
	assert.JSONEq(t, `{"type":"object"}`, args[schemaIndex+1])
}

func TestClaudeRunUsesRequestDirAsWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	pwdFile := filepath.Join(t.TempDir(), "pwd.txt")
	fake := writeFakeCodex(t, `
cat >/dev/null
pwd > "$CODEXCW_PWD_FILE"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-dir"}'
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"result":"ok","session_id":"sess-dir","usage":{"input_tokens":1,"output_tokens":1}}'
`)

	_, err := New(WithAgent(AgentClaude), WithExecutable(fake), WithEnv("CODEXCW_PWD_FILE="+pwdFile)).
		Run(context.Background(), Request{Prompt: "where", Dir: dir})
	require.NoError(t, err)

	pwd, err := os.ReadFile(pwdFile)
	require.NoError(t, err)
	resolved, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	assert.Equal(t, resolved, strings.TrimSpace(string(pwd)))
}

func TestValidateClaudeRequest(t *testing.T) {
	tests := []struct {
		name string
		req  Request
		want error
	}{
		{name: "missing prompt", req: Request{}, want: ErrPromptRequired},
		{
			name: "schema conflict",
			req:  Request{Prompt: "x", OutputSchemaPath: "schema.json", OutputSchema: []byte("{}")},
			want: ErrInvalidRequest,
		},
		{name: "resume id and last", req: Request{Prompt: "x", ResumeID: "id", ResumeLast: true}, want: ErrInvalidRequest},
		{name: "images", req: Request{Prompt: "x", Images: []string{"a.png"}}, want: ErrInvalidRequest},
		{name: "profile", req: Request{Prompt: "x", Profile: "work"}, want: ErrInvalidRequest},
		{name: "sandbox", req: Request{Prompt: "x", Sandbox: SandboxReadOnly}, want: ErrInvalidRequest},
		{name: "approval", req: Request{Prompt: "x", Approval: ApprovalNever}, want: ErrInvalidRequest},
		{name: "config", req: Request{Prompt: "x", Config: []ConfigOverride{{Key: "a", Value: "b"}}}, want: ErrInvalidRequest},
		{name: "enable", req: Request{Prompt: "x", Enable: []string{"f"}}, want: ErrInvalidRequest},
		{name: "disable", req: Request{Prompt: "x", Disable: []string{"f"}}, want: ErrInvalidRequest},
		{name: "strict config", req: Request{Prompt: "x", StrictConfig: true}, want: ErrInvalidRequest},
		{name: "ignore user config", req: Request{Prompt: "x", IgnoreUserConfig: true}, want: ErrInvalidRequest},
		{name: "ignore rules", req: Request{Prompt: "x", IgnoreRules: true}, want: ErrInvalidRequest},
		{name: "cyber access program", req: Request{Prompt: "x", CyberAccessProgram: CyberAccessStandard}, want: ErrInvalidRequest},
		{name: "require git repo", req: Request{Prompt: "x", RequireGitRepo: true}, want: ErrInvalidRequest},
		{name: "output last message path", req: Request{Prompt: "x", OutputLastMessagePath: "o.txt"}, want: ErrInvalidRequest},
		{name: "bypass hooks", req: Request{Prompt: "x", DangerouslyBypassHooks: true}, want: ErrInvalidRequest},
		{name: "resume all", req: Request{Prompt: "x", ResumeID: "id", ResumeAll: true}, want: ErrInvalidRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateClaudeRequest(tt.req)
			require.Error(t, err)
			assert.ErrorIs(t, err, tt.want)
		})
	}
}

func TestValidateRequestRejectsClaudeOnlyFields(t *testing.T) {
	for _, req := range []Request{
		{Prompt: "x", PermissionMode: PermissionAcceptEdits},
		{Prompt: "x", AllowedTools: []string{"Edit"}},
		{Prompt: "x", DisallowedTools: []string{"Edit"}},
	} {
		assert.ErrorIs(t, validateRequest(req), ErrInvalidRequest)
	}
}

func TestLiveClaudeRunNormalizesBashExitAndUsage(t *testing.T) {
	if os.Getenv("CODEXCW_LIVE_TEST") != "1" {
		t.Skip("set CODEXCW_LIVE_TEST=1 to run the authenticated Claude CLI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	result, err := New(WithAgent(AgentClaude)).Run(ctx, Request{
		Prompt:                   "Use Bash exactly once to run: sh -c 'exit 7'. Then briefly state the exit code.",
		Dir:                      t.TempDir(),
		Model:                    ClaudeModelHaiku,
		DangerouslyBypassSandbox: true,
	})
	require.NoError(t, err)
	assert.Positive(t, result.Usage.TotalTokens)
	assert.Positive(t, result.Usage.TotalCostUSD)
	assert.NotEmpty(t, result.Usage.ModelUsage)

	var found bool
	for _, event := range result.Events {
		if event.ItemCompleted == nil || event.ItemCompleted.Item.Type != ItemCommandExecution {
			continue
		}
		found = true
		assert.Equal(t, "failed", event.ItemCompleted.Item.Status)
		require.NotNil(t, event.ItemCompleted.Item.ExitCode)
		assert.Equal(t, 7, *event.ItemCompleted.Item.ExitCode)
	}
	assert.True(t, found, "expected a completed Bash item")
}

func TestMessagesContractFixtures(t *testing.T) {
	for _, agent := range []Agent{AgentClaude, AgentGrok} {
		t.Run(string(agent), func(t *testing.T) {
			path, err := filepath.Abs(filepath.Join("crates/codexcw/tests/fixtures/streams", string(agent)+".jsonl"))
			require.NoError(t, err)
			fake := writeFakeCodex(t, `cat "$STREAM_FIXTURE"`)
			result, err := New(WithAgent(agent), WithExecutable(fake), WithEnv("STREAM_FIXTURE="+path)).Run(context.Background(), Request{Prompt: "x", ResumeID: "session"})
			require.NoError(t, err)
			assert.JSONEq(t, `{"ok":true}`, string(result.StructuredOutput))
			var texts []string
			for _, ev := range result.Events {
				if ev.Delta != nil {
					texts = append(texts, ev.Delta.Text)
				}
			}
			assert.Contains(t, texts, "fin")
			require.NotNil(t, result.InvocationUsage)
			if agent == AgentClaude {
				assert.Equal(t, "finished", result.FinalMessage)
				require.NotNil(t, result.SessionUsage)
				assert.EqualValues(t, 84, result.SessionUsage.TotalTokens)
				assert.EqualValues(t, 24, result.InvocationUsage.TotalTokens)
				assert.EqualValues(t, 3, result.Usage.ReasoningOutputTokens)
				assert.EqualValues(t, 4, result.InvocationUsage.ModelUsage["model"].ReasoningOutputTokens)
				var child, task bool
				for _, ev := range result.Events {
					child = child || ev.ParentToolUseID == "call"
					if ev.Task != nil && ev.Task.Status == "completed" {
						task = true
						assert.Equal(t, "Sample checked", ev.Task.Summary)
						require.Equal(t, &TaskUsage{DurationMS: 120, ToolUses: 2, TotalTokens: 17}, ev.Task.Usage)
					}
				}
				assert.True(t, child)
				assert.True(t, task)
			} else {
				assert.Equal(t, "done", result.FinalMessage)
				assert.Nil(t, result.SessionUsage)
				var command *Item
				for _, ev := range result.Events {
					if ev.ItemCompleted != nil && ev.ItemCompleted.Item.Type == ItemCommandExecution {
						command = &ev.ItemCompleted.Item
					}
				}
				require.NotNil(t, command)
				assert.Equal(t, "failed", command.Status)
				require.NotNil(t, command.ExitCode)
				assert.Equal(t, 7, *command.ExitCode)
				assert.Equal(t, "ok", command.AggregatedOutput)
			}
		})
	}
}

func TestScopedUsageAvailability(t *testing.T) {
	for _, agent := range []Agent{AgentCodex, AgentGrok} {
		t.Run(string(agent), func(t *testing.T) {
			terminal := `{"type":"turn.completed"`
			if agent == AgentGrok {
				terminal = `{"type":"result","subtype":"success"`
			}
			fake := writeFakeCodex(t, "cat >/dev/null\n"+"printf '%s\\n' '"+terminal+"}' '"+terminal+",\"usage\":{\"output_tokens\":0}}' '"+terminal+"}'")
			result, err := New(WithAgent(agent), WithExecutable(fake)).Run(context.Background(), Request{Prompt: "x"})
			require.NoError(t, err)
			require.Len(t, result.Events, 3)
			assert.Nil(t, result.Events[0].InvocationUsage)
			require.NotNil(t, result.Events[1].InvocationUsage)
			assert.EqualValues(t, 0, result.Events[1].InvocationUsage.TotalTokens)
			assert.Nil(t, result.Events[2].InvocationUsage)
			require.NotNil(t, result.InvocationUsage)
		})
	}
}

func TestClaudeResultTextHistoryByParent(t *testing.T) {
	decoder := newClaudeEventDecoder()
	for _, tt := range []struct {
		line      string
		wantItems int
	}{
		{`{"type":"assistant","message":{"content":[{"type":"text","text":"older"}]}}`, 1},
		{`{"type":"assistant","message":{"content":[{"type":"text","text":"latest"}]}}`, 1},
		{`{"type":"result","result":"older"}`, 0},
		{`{"type":"result","result":"new"}`, 1},
		{`{"type":"result","result":"new"}`, 0},
		{`{"type":"result","result":"new","parent_tool_use_id":"child"}`, 1},
		{`{"type":"result","result":"new","parent_tool_use_id":"child"}`, 0},
		{`{"type":"assistant","message":{"content":[{"type":"text","text":"child only"}]},"parent_tool_use_id":"child"}`, 1},
		{`{"type":"result","result":"child only"}`, 1},
	} {
		events, err := decoder.decode([]byte(tt.line), "run", "", time.Now())
		require.NoError(t, err)
		count := 0
		for _, event := range events {
			if event.ItemCompleted != nil {
				count++
			}
		}
		assert.Equal(t, tt.wantItems, count, tt.line)
	}
}

func TestClaudeResultFailureReasons(t *testing.T) {
	decoder := newClaudeEventDecoder()
	for _, tt := range []struct {
		line   string
		failed bool
		reason string
	}{
		{`{"type":"result","is_error":false,"subtype":"success","terminal_reason":"completed"}`, false, ""},
		{`{"type":"result","is_error":true,"subtype":"success"}`, true, ""},
		{`{"type":"result","is_error":true,"subtype":"error_max_turns","terminal_reason":"","startup_failure_reason":""}`, true, "error_max_turns"},
		{`{"type":"result","is_error":true,"subtype":"error_during_execution","startup_failure_reason":"","terminal_reason":"max_turns"}`, true, "max_turns"},
		{`{"type":"result","is_error":true,"subtype":"error_during_execution","startup_failure_reason":"resume_target_not_found","terminal_reason":"other"}`, true, "resume_target_not_found"},
	} {
		events, err := decoder.decode([]byte(tt.line), "run", "", time.Now())
		require.NoError(t, err)
		require.Len(t, events, 1)
		assert.Equal(t, tt.failed, events[0].TurnFailed != nil, tt.line)
		assert.Equal(t, tt.reason, events[0].FailureReason, tt.line)
	}
}
