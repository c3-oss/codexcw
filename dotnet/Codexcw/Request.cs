namespace C3OSS.Codexcw;

/// <summary>Identifies the CLI wrapped by a <see cref="Runner"/>.</summary>
public enum Agent
{
    /// <summary>Wraps codex exec --json.</summary>
    Codex,

    /// <summary>Wraps claude -p --output-format stream-json.</summary>
    Claude,

    /// <summary>Wraps grok --output-format streaming-messages-json.</summary>
    Grok,
}

/// <summary>The Codex sandbox or mapped Grok sandbox profile.</summary>
public enum SandboxMode
{
    /// <summary>Lets the selected agent inspect files without write access.</summary>
    ReadOnly,

    /// <summary>Lets the selected agent write inside the configured workspace.</summary>
    WorkspaceWrite,

    /// <summary>Removes agent sandbox filesystem restrictions.</summary>
    DangerFullAccess,
}

/// <summary>Codex approval behavior or mapped Grok permissions.</summary>
public enum ApprovalPolicy
{
    /// <summary>Asks before commands outside Codex's trusted set.</summary>
    /// <remarks>
    /// Codex 0.167 and newer refuse <c>approval_policy="untrusted"</c>. It is still
    /// passed through for older Codex releases, and Grok runs still map it to
    /// Grok's default permission mode.
    /// </remarks>
    [Obsolete("Codex 0.167 and newer refuse approval_policy=\"untrusted\"; use OnRequest or Never for Codex runs.")]
    Untrusted,

    /// <summary>Lets Codex work in the sandbox and request approval.</summary>
    OnRequest,

    /// <summary>Prevents interactive approval prompts.</summary>
    Never,
}

/// <summary>The Cyber access program Codex requests for a run.</summary>
public enum CyberAccessProgram
{
    /// <summary>Requests the standard Cyber access program.</summary>
    Standard,

    /// <summary>Requests the Daybreak Blue program.</summary>
    DaybreakBlue,

    /// <summary>Requests the Daybreak Red program.</summary>
    DaybreakRed,
}

/// <summary>The permission behavior of a Claude or Grok run.</summary>
public enum PermissionMode
{
    /// <summary>Auto-approves file edits inside the workspace.</summary>
    AcceptEdits,

    /// <summary>Lets the selected agent choose when to request permission.</summary>
    Auto,

    /// <summary>Skips all permission checks.</summary>
    BypassPermissions,

    /// <summary>Requires explicit permission for tool use.</summary>
    Manual,

    /// <summary>Keeps the selected agent in read-only planning mode.</summary>
    Plan,

    /// <summary>Denies any action that would prompt for approval.</summary>
    DontAsk,
}

/// <summary>Model aliases accepted by the claude agent.</summary>
public static class ClaudeModels
{
    /// <summary>Selects the latest Claude Haiku model.</summary>
    public const string Haiku = "haiku";

    /// <summary>Selects the latest Claude Sonnet model.</summary>
    public const string Sonnet = "sonnet";

    /// <summary>Selects the latest Claude Opus model.</summary>
    public const string Opus = "opus";

    /// <summary>Selects the latest Claude Fable model.</summary>
    public const string Fable = "fable";
}

/// <summary>One -c key=value config override.</summary>
/// <param name="Key">The config path before the equals sign.</param>
/// <param name="Value">The config value after the equals sign.</param>
public readonly record struct ConfigOverride(string Key, string Value)
{
    /// <summary>Returns the exact key=value argument expected by codex -c.</summary>
    public override string ToString() =>
        string.IsNullOrEmpty(Key) ? Value : Key + "=" + Value;
}

/// <summary>Describes one selected-agent invocation.</summary>
public sealed record Request
{
    /// <summary>Codex thread to fork into a new thread.</summary>
    public string? ForkId { get; init; }

    /// <summary>Request incremental Messages events from Claude or Grok.</summary>
    public bool IncludePartialMessages { get; init; }

    /// <summary>The user instruction sent to the selected agent.</summary>
    public string Prompt { get; init; } = "";

    /// <summary>
    /// Additional prompt input when <see cref="Prompt"/> is empty, or extra
    /// context when <see cref="Prompt"/> is set.
    /// </summary>
    public Stream? Stdin { get; init; }

    /// <summary>The selected agent's working directory.</summary>
    public string? Dir { get; init; }

    /// <summary>Additional directories the selected agent may access.</summary>
    public IReadOnlyList<string> AddDirs { get; init; } = [];

    /// <summary>Images attached to the initial Codex prompt.</summary>
    public IReadOnlyList<string> Images { get; init; } = [];

    /// <summary>Overrides the selected agent's model for this run.</summary>
    public string? Model { get; init; }

    /// <summary>
    /// Sets the reasoning effort for this run. Codex receives it as the
    /// <c>model_reasoning_effort</c> config value and Claude as <c>--effort</c>;
    /// the grok agent receives --reasoning-effort. The value is passed through unchecked because
    /// the accepted levels depend on the agent version and the selected model.
    /// </summary>
    public string? Effort { get; init; }

    /// <summary>Selects a Codex config profile or Grok agent.</summary>
    public string? Profile { get; init; }

    /// <summary>The Codex or Grok sandbox policy.</summary>
    public SandboxMode? Sandbox { get; init; }

    /// <summary>The Codex or Grok approval policy.</summary>
    public ApprovalPolicy? Approval { get; init; }

    /// <summary>The Claude or Grok permission mode.</summary>
    public PermissionMode? PermissionMode { get; init; }

    /// <summary>Tool patterns Claude or Grok may use without prompting.</summary>
    public IReadOnlyList<string> AllowedTools { get; init; } = [];

    /// <summary>Tool patterns denied to Claude or Grok.</summary>
    public IReadOnlyList<string> DisallowedTools { get; init; } = [];

    /// <summary>Raw Codex -c config overrides.</summary>
    public IReadOnlyList<ConfigOverride> Config { get; init; } = [];

    /// <summary>Feature flags passed with --enable.</summary>
    public IReadOnlyList<string> Enable { get; init; } = [];

    /// <summary>Feature flags passed with --disable.</summary>
    public IReadOnlyList<string> Disable { get; init; } = [];

    /// <summary>Makes Codex reject unrecognized config fields.</summary>
    public bool StrictConfig { get; init; }

    /// <summary>Keeps session data on disk. Grok sessions are always persisted.</summary>
    public bool Persistent { get; init; }

    /// <summary>Skips CODEX_HOME/config.toml.</summary>
    public bool IgnoreUserConfig { get; init; }

    /// <summary>Skips user and project execpolicy .rules files.</summary>
    public bool IgnoreRules { get; init; }

    /// <summary>Requests a Codex Cyber access program.</summary>
    public CyberAccessProgram? CyberAccessProgram { get; init; }

    /// <summary>Lets Codex enforce its Git repository check.</summary>
    public bool RequireGitRepo { get; init; }

    /// <summary>A JSON Schema file path for the final response.</summary>
    public string? OutputSchemaPath { get; init; }

    /// <summary>Inline JSON Schema text for the final response.</summary>
    public string? OutputSchema { get; init; }

    /// <summary>Asks Codex to write the final message to this file.</summary>
    public string? OutputLastMessagePath { get; init; }

    /// <summary>Passes the selected agent's full bypass flag.</summary>
    public bool DangerouslyBypassSandbox { get; init; }

    /// <summary>Runs enabled hooks without persisted trust.</summary>
    public bool DangerouslyBypassHooks { get; init; }

    /// <summary>Environment variables (KEY=VALUE) appended for the agent process.</summary>
    public IReadOnlyList<string> Env { get; init; } = [];

    /// <summary>Resumes a specific agent session or thread id.</summary>
    public string? ResumeId { get; init; }

    /// <summary>Resumes the selected agent's most recent session.</summary>
    public bool ResumeLast { get; init; }

    /// <summary>Disables Codex's cwd filtering while resuming.</summary>
    public bool ResumeAll { get; init; }
}

internal static class Wire
{
    public static string Name(this Agent agent) => agent switch
    {
        Agent.Codex => "codex",
        Agent.Claude => "claude",
        Agent.Grok => "grok",
        _ => throw new InvalidRequestException($"unknown agent {(int)agent}"),
    };

    public static string ToWire(this SandboxMode mode) => mode switch
    {
        SandboxMode.ReadOnly => "read-only",
        SandboxMode.WorkspaceWrite => "workspace-write",
        SandboxMode.DangerFullAccess => "danger-full-access",
        _ => throw new InvalidRequestException($"unknown sandbox mode {(int)mode}"),
    };

    public static string ToWire(this ApprovalPolicy policy) => policy switch
    {
#pragma warning disable CS0618
        ApprovalPolicy.Untrusted => "untrusted",
#pragma warning restore CS0618
        ApprovalPolicy.OnRequest => "on-request",
        ApprovalPolicy.Never => "never",
        _ => throw new InvalidRequestException($"unknown approval policy {(int)policy}"),
    };

    public static string ToWire(this CyberAccessProgram program) => program switch
    {
        CyberAccessProgram.Standard => "standard",
        CyberAccessProgram.DaybreakBlue => "daybreak_blue",
        CyberAccessProgram.DaybreakRed => "daybreak_red",
        _ => throw new InvalidRequestException($"unknown cyber access program {(int)program}"),
    };

    public static string ToWire(this PermissionMode mode) => mode switch
    {
        PermissionMode.AcceptEdits => "acceptEdits",
        PermissionMode.Auto => "auto",
        PermissionMode.BypassPermissions => "bypassPermissions",
        PermissionMode.Manual => "manual",
        PermissionMode.Plan => "plan",
        PermissionMode.DontAsk => "dontAsk",
        _ => throw new InvalidRequestException($"unknown permission mode {(int)mode}"),
    };
}
