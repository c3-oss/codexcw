"""Smoke tests for codexcw, driven by a fake `codex` so they run without a real
Codex install. Unix-only (the fixture is a shell script)."""

from __future__ import annotations

import os
import stat
import sys
from pathlib import Path

import pytest

import codexcw
import codexcw.aio
from codexcw import (
    AccountUsageRequest,
    ClaudeAccountUsageRequest,
    CodexcwError,
    Request,
    Runner,
    get_account_usage,
    get_claude_account_usage,
)

pytestmark = pytest.mark.skipif(
    sys.platform == "win32", reason="fixture is a POSIX shell script"
)

FAKE_CODEX = Path(__file__).parent / "fixtures" / "fake_codex.sh"
FAKE_CLAUDE = Path(__file__).parent / "fixtures" / "fake_claude.sh"
FAKE_GROK = Path(__file__).parent / "fixtures" / "fake_grok.sh"


@pytest.fixture(autouse=True)
def _executable_fixture():
    FAKE_CODEX.chmod(FAKE_CODEX.stat().st_mode | stat.S_IEXEC)
    FAKE_CLAUDE.chmod(FAKE_CLAUDE.stat().st_mode | stat.S_IEXEC)
    FAKE_GROK.chmod(FAKE_GROK.stat().st_mode | stat.S_IEXEC)


def _runner_with_capture(tmp_path: Path) -> tuple[Runner, Path, Path]:
    args_file = tmp_path / "args.txt"
    stdin_file = tmp_path / "stdin.txt"
    runner = Runner(
        executable=str(FAKE_CODEX),
        env={
            "CODEXCW_ARGS_FILE": str(args_file),
            "CODEXCW_STDIN_FILE": str(stdin_file),
        },
    )
    return runner, args_file, stdin_file


def _usage_fake(tmp_path: Path) -> Path:
    fake = tmp_path / "codex-usage"
    fake.write_text(
        """#!/bin/sh
set -eu
: >"$CODEXCW_ARGS_FILE"
for arg in "$@"; do
  printf '%s\\n' "$arg" >>"$CODEXCW_ARGS_FILE"
done
printf '%s\\n' "$CODEX_HOME" >"$CODEXCW_ENV_FILE"
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialized"'*) ;;
    *'"method":"initialize"'*) printf '%s\\n' '{"id":1,"result":{}}' ;;
    *'"method":"account/rateLimits/read"'*)
      printf '%s\\n' '{"id":2,"result":{"rateLimits":{"limitId":null,"limitName":null,"planType":"pro","rateLimitReachedType":null,"primary":{"usedPercent":12.5,"windowDurationMins":300,"resetsAt":1766948068},"credits":{"hasCredits":true,"unlimited":false,"balance":"7"},"individualLimit":{"limit":"100","used":25,"remainingPercent":"75","resetsAt":"1768000000"}},"rateLimitsByLimitId":{"spark":{"limitName":"Codex Spark","primary":{"usedPercent":8,"windowDurationMins":300,"resetsAt":1767000000}}}}}'
      ;;
    *'"method":"account/usage/read"'*)
      printf '%s\\n' '{"id":3,"result":{"summary":{"lifetimeTokens":"12345678901234567890","peakDailyTokens":456,"longestRunningTurnSec":"789","currentStreakDays":3,"longestStreakDays":"9"},"dailyUsageBuckets":[{"startDate":"2026-07-07","tokens":"42"}]}}'
      ;;
    *'"method":"account/read"'*)
      printf '%s\\n' '{"id":4,"result":{"account":{"type":"chatgpt","email":"stub@example.com","planType":"pro"},"requiresOpenaiAuth":false}}'
      ;;
  esac
done
"""
    )
    fake.chmod(fake.stat().st_mode | stat.S_IEXEC)
    return fake


def test_run_decodes_events_and_uses_safe_defaults(tmp_path):
    runner, args_file, stdin_file = _runner_with_capture(tmp_path)

    result = runner.run(Request(prompt="diga oi"))

    assert result.thread_id == "thread-1"
    assert result.final_message == "Oi."
    assert result.usage.input_tokens == 10
    assert len(result.events) == 4

    assert stdin_file.read_text() == "diga oi"

    args = args_file.read_text().strip().split("\n")
    assert "--json" in args
    assert "--sandbox" in args
    assert "read-only" in args
    assert 'approval_policy="never"' in args
    assert args[-1] == "-"


def test_streaming_yields_events_in_order(tmp_path):
    runner, _, _ = _runner_with_capture(tmp_path)

    session = runner.start(Request(prompt="stream"))
    types = [event.type for event in session.events()]
    result = session.wait()

    assert types == ["thread.started", "turn.started", "item.completed", "turn.completed"]
    assert result.final_message == "Oi."


def test_on_event_callback_runs_per_event(tmp_path):
    runner, _, _ = _runner_with_capture(tmp_path)
    seen = []

    result = runner.run(Request(prompt="cb"), lambda event: seen.append(event.type))

    assert len(seen) == 4
    assert result.final_message == "Oi."


def test_on_event_raise_cancels_run(tmp_path):
    runner, _, _ = _runner_with_capture(tmp_path)

    def on_event(event):
        if event.type == "turn.started":
            raise RuntimeError("stop")

    with pytest.raises(RuntimeError, match="stop"):
        runner.run(Request(prompt="boom"), on_event)


def test_missing_prompt_raises_typed_error(tmp_path):
    runner, _, _ = _runner_with_capture(tmp_path)

    with pytest.raises(CodexcwError) as excinfo:
        runner.run(Request())
    assert excinfo.value.kind == "promptRequired"


def test_cyber_access_program_is_passed_to_codex(tmp_path):
    runner, args_file, _ = _runner_with_capture(tmp_path)

    runner.run(Request(prompt="x", cyber_access_program="daybreak_blue"))

    args = args_file.read_text().strip().split("\n")
    index = args.index("--cyber-access-program")
    assert args[index + 1] == "daybreak_blue"


def test_cyber_access_program_keeps_request_positional_order():
    fields = list(Request.__dataclass_fields__)

    assert fields.index("require_git_repo") == 19
    assert fields.index("resume_all") == 28
    assert fields.index("cyber_access_program") == 29


def test_unknown_cyber_access_program_is_rejected_before_codex_starts(tmp_path):
    runner, args_file, _ = _runner_with_capture(tmp_path)

    with pytest.raises(CodexcwError) as excinfo:
        runner.run(Request(prompt="x", cyber_access_program="daybreak_green"))

    assert excinfo.value.kind == "invalidRequest"
    assert "unknown cyber access program" in str(excinfo.value)
    assert not args_file.exists()


@pytest.mark.parametrize(
    ("agent", "executable"), [("claude", FAKE_CLAUDE), ("grok", FAKE_GROK)]
)
def test_claude_and_grok_agents_reject_cyber_access_program(agent, executable):
    runner = Runner(agent=agent, executable=str(executable))

    with pytest.raises(CodexcwError) as excinfo:
        runner.run(Request(prompt="x", cyber_access_program="standard"))

    assert excinfo.value.kind == "invalidRequest"
    assert "cyber access program is not supported" in str(excinfo.value)


def test_effort_is_passed_to_codex_as_model_reasoning_effort(tmp_path):
    runner, args_file, _ = _runner_with_capture(tmp_path)

    runner.run(Request(prompt="x", effort="ultra"))

    args = args_file.read_text().strip().split("\n")
    index = args.index('model_reasoning_effort="ultra"')
    assert args[index - 1] == "-c"


def test_effort_is_appended_after_existing_request_fields():
    fields = list(Request.__dataclass_fields__)

    assert fields.index("cyber_access_program") == 29
    assert fields.index("effort") == 30


def test_invalid_agent_is_rejected_instead_of_falling_back_to_codex():
    with pytest.raises(CodexcwError) as excinfo:
        Runner(agent="unknown-agent")
    assert excinfo.value.kind == "invalidRequest"
    assert "unknown agent" in str(excinfo.value)
    with pytest.raises(ValueError, match="unknown agent"):
        codexcw._codexcw.Runner(agent="unknown-agent")


def test_run_many_collects_results(tmp_path):
    runner, _, _ = _runner_with_capture(tmp_path)

    group = runner.run_many(
        [Request(prompt="a"), Request(prompt="b"), Request(prompt="c")],
        max_concurrent=2,
    )

    event_count = sum(1 for _ in group.events())
    results = group.wait()

    assert len(results) == 3
    assert event_count > 0
    for result in results:
        assert result.error is None
        assert result.result.final_message == "Oi."


def test_claude_agent_normalizes_events(tmp_path):
    args_file = tmp_path / "args.txt"
    stdin_file = tmp_path / "stdin.txt"
    runner = Runner(
        agent=codexcw.AGENT_CLAUDE,
        executable=str(FAKE_CLAUDE),
        env={
            "CODEXCW_ARGS_FILE": str(args_file),
            "CODEXCW_STDIN_FILE": str(stdin_file),
        },
    )

    result = runner.run(
        Request(
            prompt="create hello.txt",
            model=codexcw.CLAUDE_MODEL_HAIKU,
            effort="high",
            permission_mode=codexcw.PERMISSION_ACCEPT_EDITS,
        )
    )

    assert result.thread_id == "sess-1"
    assert result.final_message == "Done."
    assert result.usage.input_tokens == 18
    assert result.usage.cached_input_tokens == 45921
    assert result.usage.cache_creation_input_tokens == 3944
    assert result.usage.output_tokens == 380
    assert result.usage.total_tokens == 50263
    assert result.usage.total_cost_usd == 0.013562
    model_usage = result.usage.model_usage["claude-haiku-4-5-20251001"]
    assert model_usage.input_tokens == 18
    assert model_usage.output_tokens == 380
    assert model_usage.cache_read_input_tokens == 45921
    assert model_usage.cache_creation_input_tokens == 3944
    assert model_usage.web_search_requests == 0
    assert model_usage.cost_usd == 0.013562
    assert model_usage.context_window == 200000
    assert model_usage.max_output_tokens == 32000
    assert [event.type for event in result.events] == [
        "thread.started",
        "turn.started",
        "item.completed",
        "item.started",
        "item.completed",
        "item.completed",
        "item.completed",
        "turn.completed",
    ]
    file_change = result.events[4].item
    assert file_change.type == "file_change"
    assert file_change.changes[0].path == "/work/hello.txt"
    assert file_change.changes[0].kind == "add"
    assert file_change.aggregated_output == "File created successfully"
    assert result.events[5].item.id != result.events[6].item.id
    assert codexcw.PERMISSION_AUTO == "auto"
    assert codexcw.PERMISSION_MANUAL == "manual"

    assert stdin_file.read_text() == "create hello.txt"
    args = args_file.read_text().strip().split("\n")
    assert args[0] == "-p"
    assert "stream-json" in args
    assert "--verbose" in args
    assert "--model" in args
    assert "haiku" in args
    assert args[args.index("--effort") + 1] == "high"
    assert "--permission-mode" in args
    assert "acceptEdits" in args
    assert "--no-session-persistence" in args


def test_claude_model_aliases_match_the_cli():
    assert codexcw.CLAUDE_MODEL_HAIKU == "haiku"
    assert codexcw.CLAUDE_MODEL_SONNET == "sonnet"
    assert codexcw.CLAUDE_MODEL_OPUS == "opus"
    assert codexcw.CLAUDE_MODEL_FABLE == "fable"
    assert "CLAUDE_MODEL_FABLE" in codexcw.__all__


def test_claude_agent_rejects_codex_only_fields(tmp_path):
    runner = Runner(agent=codexcw.AGENT_CLAUDE, executable=str(FAKE_CLAUDE))

    with pytest.raises(CodexcwError) as excinfo:
        runner.run(Request(prompt="x", sandbox="read-only"))
    assert excinfo.value.kind == "invalidRequest"


def test_claude_failures_use_claude_error_kind():
    runner = Runner(
        agent=codexcw.AGENT_CLAUDE,
        executable=str(FAKE_CLAUDE),
        env={"CODEXCW_CLAUDE_ERROR": "1"},
    )

    session = runner.start(Request(prompt="fail"))
    events = list(session.events())
    with pytest.raises(CodexcwError) as excinfo:
        session.wait()
    assert excinfo.value.kind == "claude"
    assert "Claude fixture failure" in str(excinfo.value)
    failed = next(event for event in events if event.type == "turn.failed")
    assert failed.usage.total_tokens == 10


def test_grok_agent_normalizes_streaming_messages(tmp_path):
    args_file = tmp_path / "args.txt"
    stdin_file = tmp_path / "stdin.txt"
    runner = Runner(
        agent=codexcw.AGENT_GROK,
        executable=str(FAKE_GROK),
        env={
            "CODEXCW_ARGS_FILE": str(args_file),
            "CODEXCW_STDIN_FILE": str(stdin_file),
        },
    )

    result = runner.run(
        Request(
            prompt="inspect",
            stdin="extra context",
            effort="high",
            allowed_tools=["Bash(git *)"],
        )
    )

    assert result.thread_id == "grok-session"
    assert result.final_message == "Done."
    assert result.usage.total_tokens == 23
    assert result.usage.reasoning_output_tokens == 0
    command = next(
        event.item
        for event in result.events
        if event.type == "item.completed"
        and event.item is not None
        and event.item.type == "command_execution"
    )
    assert command.command == "printf hi"
    assert command.aggregated_output == "hi\n"
    assert command.exit_code == 0
    assert (
        stdin_file.read_text()
        == "inspect\n\n<stdin>\nextra context\n</stdin>\n"
    )

    args = args_file.read_text().strip().split("\n")
    for expected in [
        "streaming-messages-json",
        "--verbatim",
        "--prompt-file",
        "--sandbox",
        "read-only",
        "--permission-mode",
        "dontAsk",
        "--allow",
        "Bash(git *)",
    ]:
        assert expected in args
    assert args[args.index("--reasoning-effort") + 1] == "high"
    prompt_index = args.index("--prompt-file")
    assert not Path(args[prompt_index + 1]).exists()


def test_grok_failures_use_grok_error_kind():
    runner = Runner(
        agent=codexcw.AGENT_GROK,
        executable=str(FAKE_GROK),
        env={"CODEXCW_GROK_ERROR": "1"},
    )

    with pytest.raises(CodexcwError) as excinfo:
        runner.run(Request(prompt="fail"))
    assert excinfo.value.kind == "grok"
    assert "maximum number of turns" in str(excinfo.value)


def test_get_claude_account_usage_reads_report(tmp_path):
    args_file = tmp_path / "claude-usage-args.txt"
    stdin_file = tmp_path / "claude-usage-stdin.txt"
    usage = get_claude_account_usage(
        ClaudeAccountUsageRequest(
            executable=str(FAKE_CLAUDE),
            env={
                "CODEXCW_ARGS_FILE": str(args_file),
                "CODEXCW_STDIN_FILE": str(stdin_file),
            },
            timeout=5.0,
        )
    )

    assert "currently using your subscription" in usage.report
    windows = [
        (window.label, window.used_percent, window.resets_at)
        for window in usage.windows
    ]
    assert windows == [
        (
            "Current session",
            13.0,
            "Jul 16 at 3:50pm (America/Sao_Paulo)",
        ),
        (
            "Current week (all models)",
            5.0,
            "Jul 18 at 9am (America/Sao_Paulo)",
        ),
    ]
    assert '"type":"result"' in usage.raw
    assert stdin_file.read_text() == "/usage"
    args = args_file.read_text().strip().split("\n")
    assert "-p" in args
    assert "--output-format" in args
    assert "json" in args
    assert "--no-session-persistence" in args


@pytest.mark.parametrize("timeout", [-1.0, float("nan"), float("inf")])
def test_get_claude_account_usage_rejects_invalid_timeout(timeout):
    with pytest.raises(CodexcwError) as excinfo:
        get_claude_account_usage(ClaudeAccountUsageRequest(timeout=timeout))
    assert excinfo.value.kind == "invalidRequest"
    assert "finite non-negative" in str(excinfo.value)


def test_run_many_preserves_request_conversion_errors(tmp_path):
    runner, _, _ = _runner_with_capture(tmp_path)

    group = runner.run_many(
        [
            Request(prompt="bad sandbox", sandbox="bogus"),
            Request(prompt="valid"),
            Request(prompt="bad approval", approval="bogus"),
        ]
    )

    event_indices = [run_event.index for run_event in group.events()]
    results = group.wait()

    assert [result.index for result in results] == [0, 1, 2]
    assert event_indices
    assert set(event_indices) == {1}

    assert isinstance(results[0].error, CodexcwError)
    assert results[0].error.kind == "invalidRequest"
    assert "unknown sandbox mode: bogus" in str(results[0].error)
    assert results[0].result is None

    assert results[1].error is None
    assert results[1].result.final_message == "Oi."

    assert isinstance(results[2].error, CodexcwError)
    assert results[2].error.kind == "invalidRequest"
    assert "unknown approval policy: bogus" in str(results[2].error)
    assert results[2].result is None


def test_get_account_usage_reads_limits(tmp_path):
    fake = _usage_fake(tmp_path)
    args_file = tmp_path / "usage-args.txt"
    env_file = tmp_path / "usage-env.txt"
    codex_home = tmp_path / "codex-home"

    usage = get_account_usage(
        AccountUsageRequest(
            executable=str(fake),
            env={
                "CODEXCW_ARGS_FILE": str(args_file),
                "CODEXCW_ENV_FILE": str(env_file),
                "CODEX_HOME": str(codex_home),
            },
            timeout=5.0,
        )
    )

    assert usage.account.email == "stub@example.com"
    assert usage.rate_limits.plan_type == "pro"
    assert usage.rate_limits.primary.used_percent == 12.5
    assert usage.rate_limits.credits.balance == "7"
    assert usage.rate_limits.individual_limit.remaining_percent == 75.0
    assert usage.rate_limits_by_limit_id["spark"].limit_name == "Codex Spark"
    assert usage.token_usage.summary.lifetime_tokens == "12345678901234567890"
    assert usage.token_usage.summary.peak_daily_tokens == "456"
    assert usage.token_usage.daily_usage_buckets[0].tokens == "42"
    assert "rateLimits" in usage.raw_rate_limits
    assert "lifetimeTokens" in usage.raw_token_usage
    assert args_file.read_text().strip().split("\n") == [
        "-s",
        "read-only",
        "-a",
        "never",
        "app-server",
        "--stdio",
    ]
    assert env_file.read_text() == f"{codex_home}\n"


def test_get_account_usage_timeout_raises(tmp_path):
    fake = tmp_path / "codex-usage-slow"
    fake.write_text(
        """#!/bin/sh
set -eu
while IFS= read -r line; do
  case "$line" in
    *'"method":"initialized"'*) ;;
    *'"method":"initialize"'*) printf '%s\\n' '{"id":1,"result":{}}' ;;
    *'"method":"account/rateLimits/read"'*)
      printf '%s\\n' '{"id":2,"result":{"rateLimits":{"planType":"pro"}}}'
      ;;
    *'"method":"account/usage/read"'*) sleep 5 ;;
  esac
done
"""
    )
    fake.chmod(fake.stat().st_mode | stat.S_IEXEC)

    with pytest.raises(CodexcwError) as excinfo:
        get_account_usage(AccountUsageRequest(executable=str(fake), timeout=0.2))

    assert excinfo.value.kind == "process"
    assert "timeout" in str(excinfo.value)


@pytest.mark.parametrize(
    "timeout",
    [-1.0, float("nan"), float("inf"), float("-inf"), sys.float_info.max],
)
def test_get_account_usage_rejects_invalid_timeout(timeout):
    with pytest.raises(CodexcwError) as excinfo:
        get_account_usage(AccountUsageRequest(timeout=timeout))

    assert excinfo.value.kind == "invalidRequest"
    assert "account usage timeout must be finite, non-negative" in str(excinfo.value)


async def test_async_run_and_stream(tmp_path):
    args_file = tmp_path / "args.txt"
    stdin_file = tmp_path / "stdin.txt"
    runner = codexcw.aio.Runner(
        executable=str(FAKE_CODEX),
        env={
            "CODEXCW_ARGS_FILE": str(args_file),
            "CODEXCW_STDIN_FILE": str(stdin_file),
        },
    )

    session = await runner.start(Request(prompt="oi"))
    types = [event.type async for event in session.events()]
    result = await session.wait()

    assert types == ["thread.started", "turn.started", "item.completed", "turn.completed"]
    assert result.final_message == "Oi."


async def test_async_get_account_usage(tmp_path):
    fake = _usage_fake(tmp_path)
    usage = await codexcw.aio.get_account_usage(
        AccountUsageRequest(
            executable=str(fake),
            env={
                "CODEXCW_ARGS_FILE": str(tmp_path / "async-args.txt"),
                "CODEXCW_ENV_FILE": str(tmp_path / "async-env.txt"),
                "CODEX_HOME": str(tmp_path),
            },
        )
    )

    assert usage.account.email == "stub@example.com"
    assert usage.rate_limits_by_limit_id["spark"].limit_name == "Codex Spark"
    assert usage.token_usage.daily_usage_buckets[0].tokens == "42"


async def test_async_get_claude_account_usage(tmp_path):
    usage = await codexcw.aio.get_claude_account_usage(
        ClaudeAccountUsageRequest(
            executable=str(FAKE_CLAUDE),
            env={
                "CODEXCW_ARGS_FILE": str(tmp_path / "async-claude-args.txt"),
                "CODEXCW_STDIN_FILE": str(tmp_path / "async-claude-stdin.txt"),
            },
        )
    )

    assert usage.windows[0].label == "Current session"
    assert usage.windows[0].used_percent == 13.0


@pytest.mark.parametrize(
    "timeout",
    [-1.0, float("nan"), float("inf"), float("-inf"), sys.float_info.max],
)
async def test_async_get_account_usage_rejects_invalid_timeout(timeout):
    with pytest.raises(CodexcwError) as excinfo:
        await codexcw.aio.get_account_usage(AccountUsageRequest(timeout=timeout))

    assert excinfo.value.kind == "invalidRequest"
    assert "account usage timeout must be finite, non-negative" in str(excinfo.value)


@pytest.mark.skipif(
    os.environ.get("CODEXCW_LIVE_CODEX") != "1",
    reason="set CODEXCW_LIVE_CODEX=1 to run against the real codex executable",
)
def test_live_get_account_usage_and_fast_mode(tmp_path):
    usage = get_account_usage()
    assert usage.raw_rate_limits

    runner = Runner()
    result = runner.run(
        Request(
            prompt="Responda exatamente: OK",
            dir=str(tmp_path),
            ignore_rules=True,
            config=[codexcw.ConfigOverride(key="service_tier", value='"priority"')],
        )
    )

    assert "OK" in result.final_message.upper()


def test_replay_agent_stream_contracts():
    fixtures = Path(__file__).resolve().parents[3] / "crates/codexcw/tests/fixtures/streams"

    def replay(agent, flag, **options):
        runner = Runner(
            agent=agent,
            executable=str(fixtures / "replay.sh"),
            env={"STREAM_FIXTURE": str(fixtures / (agent + ".jsonl")), "EXPECT_FLAG": flag},
        )
        return runner.run(Request(prompt="replay", **options))

    codex = replay("codex", "fork", fork_id="previous")
    assert codex.final_message == "DONE"
    assert codex.invocation_usage is None
    assert codex.session_usage.cache_creation_input_tokens == 3
    assert next(e.item for e in codex.events if e.type == "item.updated").todos[0].completed
    mcp = next(e.item.mcp for e in codex.events if e.item and e.item.id == "mcp")
    assert mcp.result.structured_content == {"color": "GOLD"}
    searches = [e.item.web_search for e in codex.events if e.item and e.item.web_search]
    assert searches[0].results is None
    assert searches[1].results[0].title == "Example"
    assert searches[2].results == []

    claude = replay("claude", "--include-partial-messages", include_partial_messages=True)
    assert claude.final_message == "finished"
    assert claude.structured_output == {"ok": True}
    assert claude.invocation_usage.total_tokens == 24
    assert claude.session_usage.total_tokens == 84
    assert any(e.delta for e in claude.events)
    assert claude.events[-1].structured_output is None
    assert [e.item.text for e in claude.events if e.item and e.item.type == "agent_message"] == [
        "waiting", "child answer", "finished",
    ]
    task = next(e.task for e in claude.events if e.task and e.task.usage)
    assert task.summary == "Sample checked"
    assert (task.usage.duration_ms, task.usage.tool_uses, task.usage.total_tokens) == (120, 2, 17)

    grok = replay("grok", "--include-partial-messages", include_partial_messages=True)
    assert next(e.item for e in grok.events if e.item and e.item.exit_code == 7).status == "failed"
    assert grok.structured_output == {"ok": True}


def test_claude_failure_reason_without_init():
    fixtures = Path(__file__).resolve().parents[3] / "crates/codexcw/tests/fixtures/streams"
    runner = Runner(
        agent="claude",
        executable=str(fixtures / "replay.sh"),
        env={"STREAM_FIXTURE": str(fixtures / "startup-failure.jsonl"), "STREAM_EXIT": "1"},
    )
    with pytest.raises(CodexcwError) as caught:
        runner.run(Request(prompt="test", resume_id="missing"))
    assert caught.value.failure_reason == "resume_target_not_found"
