"""Type stubs for the native `_codexcw` extension module."""

from typing import Iterator, List, Optional

class PyModelUsage:
    reasoning_output_tokens: int
    input_tokens: int
    output_tokens: int
    cache_read_input_tokens: int
    cache_creation_input_tokens: int
    web_search_requests: int
    cost_usd: float
    context_window: int
    max_output_tokens: int

class PyUsage:
    input_tokens: int
    cached_input_tokens: int
    cache_creation_input_tokens: int
    output_tokens: int
    reasoning_output_tokens: int
    total_tokens: int
    total_cost_usd: float
    model_usage: dict[str, PyModelUsage]

class PyStreamDelta:
    kind: str
    text: str
    index: Optional[int]

class PyTaskUsage:
    duration_ms: int
    tool_uses: int
    total_tokens: int

class PyTaskUpdate:
    description: str
    summary: str
    usage: Optional[PyTaskUsage]
    kind: str
    id: str
    run_id: str
    tool_use_id: str
    status: str

class PyWebSearchAction:
    kind: str
    query: Optional[str]
    queries: List[str]
    url: Optional[str]
    pattern: Optional[str]

class PyWebSearchResult:
    kind: Optional[str]
    title: Optional[str]
    url: Optional[str]
    domain: Optional[str]
    snippet: Optional[str]
    ref_id: Optional[str]
    raw: object

class PyWebSearch:
    query: str
    action: Optional[PyWebSearchAction]
    results: Optional[List[PyWebSearchResult]]

class PyMcpResult:
    content: List[object]
    structured_content: Optional[object]
    meta: Optional[object]

class PyMcpCall:
    server: str
    tool: str
    arguments: Optional[object]
    result: Optional[PyMcpResult]
    error: Optional[str]

class PyTodoStep:
    text: str
    completed: bool

class PyFileChange:
    path: str
    kind: str

class PyItem:
    phase: Optional[str]
    web_search: Optional[PyWebSearch]
    mcp: Optional[PyMcpCall]
    todos: Optional[List[PyTodoStep]]
    id: str
    type: str
    status: str
    text: str
    message: str
    command: str
    aggregated_output: str
    exit_code: Optional[int]
    raw: str
    changes: List[PyFileChange]
    tool: str
    sender_thread_id: str
    receiver_thread_ids: List[str]

class PyEvent:
    structured_output: Optional[object]
    invocation_usage: Optional[PyUsage]
    session_usage: Optional[PyUsage]
    parent_tool_use_id: str
    result_index: Optional[int]
    failure_reason: str
    delta: Optional[PyStreamDelta]
    task: Optional[PyTaskUpdate]
    type: str
    run_id: str
    thread_id: str
    raw: str
    item: Optional[PyItem]
    usage: Optional[PyUsage]
    error: Optional[str]

class PyRunResult:
    structured_output: Optional[object]
    invocation_usage: Optional[PyUsage]
    session_usage: Optional[PyUsage]
    run_id: str
    thread_id: str
    final_message: str
    usage: PyUsage
    events: List[PyEvent]
    stderr: str
    started_at_ms: float
    finished_at_ms: float

class PyError:
    failure_reason: Optional[str]
    kind: str
    message: str
    code: Optional[int]
    stderr: Optional[str]
    line: Optional[int]

class PyOutcome:
    result: PyRunResult
    error: Optional[PyError]

class PyAccountUsageAccount:
    type: str
    email: str
    plan_type: str
    requires_openai_auth: bool

class PyAccountRateLimits:
    limit_id: str
    limit_name: str
    primary: Optional[PyAccountRateLimitWindow]
    secondary: Optional[PyAccountRateLimitWindow]
    credits: Optional[PyAccountCredits]
    individual_limit: Optional[PyAccountSpendLimit]
    plan_type: str
    rate_limit_reached_type: str

class PyAccountRateLimitWindow:
    used_percent: float
    window_duration_mins: int
    resets_at: int

class PyAccountCredits:
    has_credits: bool
    unlimited: bool
    balance: Optional[str]

class PyAccountSpendLimit:
    limit: float
    used: float
    remaining_percent: float
    resets_at: int

class PyAccountTokenUsageSummary:
    lifetime_tokens: Optional[str]
    peak_daily_tokens: Optional[str]
    longest_running_turn_sec: Optional[str]
    current_streak_days: Optional[str]
    longest_streak_days: Optional[str]

class PyAccountTokenUsageDailyBucket:
    start_date: str
    tokens: str

class PyAccountTokenUsage:
    summary: PyAccountTokenUsageSummary
    daily_usage_buckets: List[PyAccountTokenUsageDailyBucket]

class PyAccountUsage:
    account: Optional[PyAccountUsageAccount]
    token_usage: Optional[PyAccountTokenUsage]
    rate_limits: PyAccountRateLimits
    rate_limits_by_limit_id: dict
    raw_rate_limits: str
    raw_token_usage: Optional[str]
    raw_account: Optional[str]

class PyAccountUsageOutcome:
    result: Optional[PyAccountUsage]
    error: Optional[PyError]

class PyClaudeAccountUsageWindow:
    label: str
    used_percent: float
    resets_at: str

class PyClaudeAccountUsage:
    report: str
    windows: List[PyClaudeAccountUsageWindow]
    raw: str

class PyClaudeAccountUsageOutcome:
    result: Optional[PyClaudeAccountUsage]
    error: Optional[PyError]

class PyRunEvent:
    run_id: str
    index: int
    event: PyEvent

class PyGroupResult:
    index: int
    run_id: str
    result: Optional[PyRunResult]
    error: Optional[PyError]

class Session:
    id: str
    def __iter__(self) -> Iterator[PyEvent]: ...
    def __next__(self) -> PyEvent: ...
    def next_event(self) -> Optional[PyEvent]: ...
    def wait(self) -> PyOutcome: ...
    def thread_id(self) -> str: ...
    def cancel(self) -> None: ...

class Group:
    def __iter__(self) -> Iterator[PyRunEvent]: ...
    def __next__(self) -> PyRunEvent: ...
    def next_event(self) -> Optional[PyRunEvent]: ...
    def wait(self) -> List[PyGroupResult]: ...
    def cancel(self) -> None: ...

class Runner:
    def __init__(
        self,
        *,
        executable: Optional[str] = ...,
        env: Optional[dict] = ...,
        event_buffer: Optional[int] = ...,
        stderr_limit: Optional[int] = ...,
        scan_max_bytes: Optional[int] = ...,
        default_sandbox: Optional[str] = ...,
        default_approval: Optional[str] = ...,
        agent: Optional[str] = ...,
    ) -> None: ...
    def run(self, req: object) -> PyOutcome: ...
    def start(self, req: object) -> Session: ...
    def run_many(
        self,
        reqs: list,
        max_concurrent: Optional[int] = ...,
        event_buffer: Optional[int] = ...,
    ) -> Group: ...

def get_account_usage(req: object = ...) -> PyAccountUsageOutcome: ...
def get_claude_account_usage(req: object = ...) -> PyClaudeAccountUsageOutcome: ...
