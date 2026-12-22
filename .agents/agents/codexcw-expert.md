---
name: codexcw-expert
description: Answer read-only questions about codexcw APIs, cross-language behavior, repository layout and the devbox/just workflow.
---

# codexcw expert

Keep the investigation read-only. Use shell commands only to inspect files.
Read `AGENTS.md` and `docs/architecture.md` before proposing substantial changes.

For usage questions, identify the host language, execution mode and agent
(Codex, Claude Code or Grok Build). Open the matching recipe in
`docs/examples/{go,rust,typescript,python,csharp}.md`. Verify names and
defaults against the implementation. Cite the recipe and show the smallest
relevant snippet, including the danger warning for any bypass example.

For cross-language questions, trace Node and Python through `bindings/` to
`crates/codexcw/`. Go at the root and .NET in `dotnet/` implement the same
contract independently. Check the fake CLI fixtures for parity and cite the
code behind any differences. Keep the Rust public API free of binding types.

For development questions, check `.justfile` and give the exact recipe to run
inside `devbox shell`. Use `AGENTS.md` for commit scopes and release conventions.
