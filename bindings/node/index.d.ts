// Public TypeScript API for @c3-oss/codexcw.

/** The CLI wrapped by a {@link Runner}. */
export type Agent = 'codex' | 'claude' | 'grok'

/** Sandbox policy passed to Codex or Grok. */
export type SandboxMode = 'read-only' | 'workspace-write' | 'danger-full-access'

/**
 * Approval policy mapped to Codex or Grok permissions.
 *
 * `'untrusted'` is deprecated: Codex 0.167 and newer refuse it and exit before
 * the run starts, so use `'on-request'` or `'never'` for Codex runs. It is still
 * passed through for older Codex releases, and Grok runs still map it to
 * Grok's default permission mode.
 */
export type ApprovalPolicy = 'untrusted' | 'on-request' | 'never'

/** Cyber access program requested from Codex. */
export type CyberAccessProgram = 'standard' | 'daybreak_blue' | 'daybreak_red'

/** Permission mode passed to Claude or Grok. */
export type PermissionModeValue =
  | 'acceptEdits'
  | 'auto'
  | 'bypassPermissions'
  | 'manual'
  | 'plan'
  | 'dontAsk'

/** Model aliases accepted by the claude agent's `model` field. */
export declare const ClaudeModel: {
  readonly Haiku: 'haiku'
  readonly Sonnet: 'sonnet'
  readonly Opus: 'opus'
  readonly Fable: 'fable'
}

/** Permission modes accepted by the claude agent's `permissionMode` field. */
export declare const PermissionMode: {
  readonly AcceptEdits: 'acceptEdits'
  readonly Auto: 'auto'
  readonly BypassPermissions: 'bypassPermissions'
  readonly Manual: 'manual'
  readonly Plan: 'plan'
  readonly DontAsk: 'dontAsk'
}

/** One `-c key=value` config override. */
export interface ConfigOverride {
  key: string
  value: string
}

/** Per-model usage reported by an agent. */
export interface ModelUsage {
  reasoningOutputTokens: number
  inputTokens: number
  outputTokens: number
  cacheReadInputTokens: number
  cacheCreationInputTokens: number
  webSearchRequests: number
  costUsd: number
  contextWindow: number
  maxOutputTokens: number
}

/** Token usage reported by an agent. */
export interface Usage {
  inputTokens: number
  cachedInputTokens: number
  cacheCreationInputTokens: number
  outputTokens: number
  reasoningOutputTokens: number
  totalTokens: number
  totalCostUsd: number
  modelUsage: Record<string, ModelUsage>
}

/** Options for reading Codex account usage. */
export interface AccountUsageRequest {
  executable?: string
  env?: Record<string, string>
  /** Per-request JSON-RPC timeout in milliseconds. Defaults to 10 seconds. */
  timeoutMs?: number
}

/** Options for reading Claude account usage. */
export interface ClaudeAccountUsageRequest {
  executable?: string
  env?: Record<string, string>
  /** Timeout in milliseconds. Defaults to 10 seconds. */
  timeoutMs?: number
}

/** One Claude usage window. */
export interface ClaudeAccountUsageWindow {
  label: string
  usedPercent: number
  resetsAt: string
}

/** Claude account usage reported by the `/usage` command. */
export interface ClaudeAccountUsage {
  report: string
  windows: ClaudeAccountUsageWindow[]
  /** Original Claude JSON output. */
  raw: string
}

/** Codex account limits and credits. */
export interface AccountUsage {
  account?: AccountUsageAccount
  tokenUsage?: AccountTokenUsage
  rateLimits: AccountRateLimits
  rateLimitsByLimitId: Record<string, AccountRateLimits>
  rawRateLimits: string
  rawTokenUsage?: string
  rawAccount?: string
}

/** Authenticated account reported by Codex. */
export interface AccountUsageAccount {
  type: string
  email: string
  planType: string
  requiresOpenaiAuth: boolean
}

/** One Codex rate-limit set. */
export interface AccountRateLimits {
  limitId: string
  limitName: string
  primary?: AccountRateLimitWindow
  secondary?: AccountRateLimitWindow
  credits?: AccountCredits
  individualLimit?: AccountSpendLimit
  planType: string
  rateLimitReachedType: string
}

/** One account usage window. */
export interface AccountRateLimitWindow {
  usedPercent: number
  windowDurationMins: number
  resetsAt: number
}

/** Codex credit balance snapshot. */
export interface AccountCredits {
  hasCredits: boolean
  unlimited: boolean
  balance?: string
}

/** Individual spend or credit-control limit. */
export interface AccountSpendLimit {
  limit: number
  used: number
  remainingPercent: number
  resetsAt: number
}

/** Account token-usage summary reported by Codex. */
export interface AccountTokenUsage {
  summary: AccountTokenUsageSummary
  dailyUsageBuckets: AccountTokenUsageDailyBucket[]
}

/** Aggregate account token-usage metrics. */
export interface AccountTokenUsageSummary {
  lifetimeTokens?: string
  peakDailyTokens?: string
  longestRunningTurnSec?: string
  currentStreakDays?: string
  longestStreakDays?: string
}

/** One daily account token-usage bucket. */
export interface AccountTokenUsageDailyBucket {
  startDate: string
  tokens: string
}

export interface StreamDelta {
  kind: string
  text: string
  index?: number
}

export interface TaskUsage {
  durationMs: number
  toolUses: number
  totalTokens: number
}

export interface TaskUpdate {
  description: string
  summary: string
  usage?: TaskUsage
  kind: string
  id: string
  runId: string
  toolUseId: string
  status: string
}

export interface WebSearchAction {
  kind: string
  query?: string
  queries: string[]
  url?: string
  pattern?: string
}

export interface WebSearchResult {
  kind?: string
  title?: string
  url?: string
  domain?: string
  snippet?: string
  refId?: string
  raw: unknown
}

export interface WebSearch {
  query: string
  action?: WebSearchAction
  results?: WebSearchResult[]
}

export interface McpResult {
  content: unknown[]
  structuredContent?: unknown
  meta?: unknown
}

export interface McpCall {
  server: string
  tool: string
  arguments?: unknown
  result?: McpResult
  error?: string
}

export interface TodoStep {
  text: string
  completed: boolean
}

/** One file edit inside a `file_change` item. */
export interface FileChange {
  path: string
  kind: string
}

/** A typed projection of an agent item. */
export interface Item {
  phase?: string
  webSearch?: WebSearch
  mcp?: McpCall
  todos?: TodoStep[]
  id: string
  type: string
  status: string
  text: string
  message: string
  command: string
  aggregatedOutput: string
  exitCode?: number
  raw: string
  changes: FileChange[]
  tool: string
  senderThreadId: string
  receiverThreadIds: string[]
}

/** One decoded agent event. */
export interface CodexEvent {
  structuredOutput?: unknown
  invocationUsage?: Usage
  sessionUsage?: Usage
  parentToolUseId: string
  resultIndex?: number
  failureReason: string
  delta?: StreamDelta
  task?: TaskUpdate
  type: string
  runId: string
  threadId: string
  /** The original JSON event text. */
  raw: string
  /** Set for item start, update and completion events. */
  item?: Item
  /** Usage on completed and failed turns. */
  usage?: Usage
  /** Set for `error` and `turn.failed`. */
  error?: string
}

/** Summary of a completed run. */
export interface RunResult {
  structuredOutput?: unknown
  invocationUsage?: Usage
  sessionUsage?: Usage
  runId: string
  threadId: string
  finalMessage: string
  usage: Usage
  events: CodexEvent[]
  stderr: string
  startedAtMs: number
  finishedAtMs: number
}

/** An agent run request. All fields are optional except prompt or stdin. */
export interface Request {
  includePartialMessages?: boolean
  forkId?: string
  prompt?: string
  stdin?: string
  dir?: string
  addDirs?: string[]
  images?: string[]
  model?: string
  /**
   * Reasoning effort: Codex `model_reasoning_effort`, Claude `--effort`.
   * Passed through unchecked; the grok agent receives --reasoning-effort.
   */
  effort?: string
  profile?: string
  sandbox?: SandboxMode
  approval?: ApprovalPolicy
  /** Claude or Grok permission mode. */
  permissionMode?: PermissionModeValue
  /** Tool patterns Claude or Grok may use without prompting. */
  allowedTools?: string[]
  /** Tool patterns denied to Claude or Grok. */
  disallowedTools?: string[]
  config?: ConfigOverride[]
  enable?: string[]
  disable?: string[]
  strictConfig?: boolean
  persistent?: boolean
  ignoreUserConfig?: boolean
  ignoreRules?: boolean
  /** Codex Cyber access program. */
  cyberAccessProgram?: CyberAccessProgram
  requireGitRepo?: boolean
  outputSchemaPath?: string
  outputSchema?: string
  outputLastMessagePath?: string
  dangerouslyBypassSandbox?: boolean
  dangerouslyBypassHooks?: boolean
  env?: Record<string, string>
  resumeId?: string
  resumeLast?: boolean
  resumeAll?: boolean
}

/** Options for constructing a {@link Runner}. */
export interface RunnerOptions {
  /** Which agent CLI to wrap. Defaults to `codex`. */
  agent?: Agent
  executable?: string
  env?: Record<string, string>
  eventBuffer?: number
  stderrLimit?: number
  scanMaxBytes?: number
  defaultSandbox?: SandboxMode
  defaultApproval?: ApprovalPolicy
}

/** Options for {@link Runner.runMany}. */
export interface ManyOptions {
  maxConcurrent?: number
  eventBuffer?: number
}

/** One multiplexed event from {@link Runner.runMany}. */
export interface RunEvent {
  runId: string
  index: number
  event: CodexEvent
}

/** One result from {@link Runner.runMany}. */
export interface GroupResult {
  index: number
  runId: string
  result: RunResult | null
  error: CodexcwError | null
}

/** The kind discriminator on a {@link CodexcwError}. */
export type ErrorKind =
  | 'promptRequired'
  | 'invalidRequest'
  | 'exit'
  | 'decode'
  | 'codex'
  | 'claude'
  | 'grok'
  | 'handler'
  | 'cancelled'
  | 'process'

/** A typed agent run error. */
export declare class CodexcwError extends Error {
  failureReason?: string
  kind: ErrorKind
  /** Process exit code, for `exit` errors. */
  code?: number
  /** Captured stderr tail, for `exit` errors. */
  stderr?: string
  /** One-based JSONL line number, for `decode` errors. */
  line?: number
}

/** A running selected-agent process. */
export declare class Session {
  readonly id: string
  threadId(): string
  cancel(): void
  /** Streams decoded events until the process exits. */
  events(): AsyncIterableIterator<CodexEvent>
  /** Waits for the process to exit; rejects with {@link CodexcwError}. */
  wait(): Promise<RunResult>
}

/** A batch of running selected-agent processes. */
export declare class Group {
  cancel(): void
  /** Streams multiplexed events until every run finishes. */
  events(): AsyncIterableIterator<RunEvent>
  wait(): Promise<GroupResult[]>
}

/** Starts selected-agent processes with safe automation defaults. */
export declare class Runner {
  constructor(options?: RunnerOptions)
  /** Launches one process and returns a {@link Session}. */
  start(req: Request): Promise<Session>
  /**
   * Runs one process to completion. With `onEvent`, the callback runs for each
   * event; a throw cancels the run. Rejects with {@link CodexcwError}.
   */
  run(
    req: Request,
    onEvent?: (event: CodexEvent) => void | Promise<void>,
  ): Promise<RunResult>
  /** Launches many processes with bounded concurrency. */
  runMany(reqs: Request[], options?: ManyOptions): Promise<Group>
}

/** Reads Codex account usage and limits through `codex app-server`. */
export declare function getAccountUsage(
  req?: AccountUsageRequest,
): Promise<AccountUsage>

/** Reads Claude account usage through the Claude Code `/usage` command. */
export declare function getClaudeAccountUsage(
  req?: ClaudeAccountUsageRequest,
): Promise<ClaudeAccountUsage>
