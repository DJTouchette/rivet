---
tags: [mcp, protocol, era, approval, nudging, tools, resources, jsonrpc, claude]
owner: djtouchette
last_reviewed: 2026-12-28
related_paths:
  - "internal/mcp/**"
  - "internal/pins/**"
  - "internal/cli/serve.go"
  - "internal/cli/hooks.go"
---

# Mcp

Source: `internal/mcp/`

<!-- rivet:structure -->
## Structure

_Generated from the code by `rivet context refresh`. Edits here are overwritten._

- **Depends on:** capabilities, context
- **Used by:** cli

`internal/mcp/`

- `client.go`: `ElicitResult`, `Elicitor`
- `intent.go`
- `map.go`
- `modern.go`
- `server.go`: `Request`, `Response`, `RPCError`, `Tool`, `ToolCallResult`, `ContentItem`, …

`internal/pins/`

- `pins.go`: `Item`, `Provider`, `Writer`, `Registry`, `NewRegistry`
<!-- /rivet:structure -->

## High-risk files

- `internal/mcp/server.go` — fan-in: 1, churn: 6, score: 0.11

## Overview

The JSON-RPC 2.0 stdio server Claude Code talks to. It exposes two surfaces:
**tools** (built-in `rivet.*` / `rally.*` handlers plus every registered
capability, routed through the executor) and **resources** (context docs, wiki,
runbooks, code-extracted docs, and pinned tickets).

`server.go` is one large file with a flat `handleToolsCall` switch: built-in
rivet tools are matched by name first and return early; everything else falls
through to the capability registry and executor.

## Key modules

- `server.go` — routing, tool list, resource list/read, most handlers
- `client.go` — handshake era: version negotiation, mid-call elicitation
- `modern.go` — 2026-07-28: per-request metadata, `server/discover`, approval across two calls
- `map.go` — `rivet.map`, reading docs and code fresh on each call
- `intent.go` — the `rivet.intent*` tools, including the approval decision both eras share
- `handleToolsCall` — the switch; built-ins first, then registry dispatch
- `handleLearn` — writes learning entries and emits the promotion nudge
- `allDocs` — merges the four document tiers for resource listing

## Failure modes

- Policy violations and executor errors both return `IsError: true` results
  rather than JSON-RPC errors — Claude sees them as tool output, not protocol
  failures. That's intentional; don't "fix" it into an RPC error.
- **A non-zero `Result.ExitCode` also sets `IsError`.** Every in-process runner
  reserves non-zero for "the command did not do what you asked" — witness in
  particular exits 1 rather than print a test command it cannot get right.
  Without the flag that arrives as an ordinary result whose body happens to end
  in `(exit code: N)`, which reads like a tool that ran and found nothing to do.
- Loader failures in `serve.go` (context, wiki, runbooks, code docs, semantic
  scorer) all degrade to a warning on stderr and a nil slice. The server starts
  with fewer tiers rather than refusing to start. Never write loader warnings to
  stdout — stdout is the JSON-RPC channel and any stray byte corrupts the stream.

## Gotchas

- **One process serves two protocol eras.** A request with any
  `io.modelcontextprotocol/*` version, capability or client key in `params._meta`
  (or `server/discover`) goes to `handleModern`; everything else is
  handshake-era. Client state lives on `Request.client`, never read `s.client`
  in a handler: a modern request must not inherit what `initialize` said.
- **2026-07-28 forbids the server sending requests**, so `conn.request` is
  handshake-only. `rivet.intent-approve` returns `input_required` and finishes
  on the client's retry. The answer arrives in `params.inputResponses`, beside
  `arguments`, which is what keeps it out of the model's reach. It counts only
  with a `requestState` this process issued, once, for that proposal, within
  an hour; both eras refuse if the draft changed while the prompt was open.
- Results need `resultType`, and list/read/discover results need `ttlMs` and
  `cacheScope`; `modernResult` adds them. A new cacheable method needs a
  `cacheTTL` entry. Missing resources are -32602 there, -32002 before.
- The one nudge left is the promotion nudge in `handleLearn`, when
  `CountActive` reaches `promoteLearningsThreshold` (10).
- **Rivet exposes no code search.** The `recon.*` tools and `rivet recon` were
  removed so the tool list is about rules and context; agents search on their
  own. Recon is still embedded for witness and code docs, see [[tool-embedding]].
- Rivet used to *also* ship bash hooks that inferred the same state by grepping
  Claude Code's transcript. They were redundant and broken, and are now deleted;
  `removeLegacyHooks` in `internal/cli/hooks.go` cleans them out of existing
  projects. **Do not reintroduce transcript-grepping.** The server observes
  every tool call directly, and logic in a Go string literal cannot be tested.
- **MCP tool names are sanitized by the client.** Rivet registers
  `witness.select` and `rivet.context-show`; Claude Code exposes them as
  `mcp__rivet__witness_select` and `mcp__rivet__rivet_context-show` — dots become
  underscores, dashes stay. Anything that matches on tool names externally (hook matchers,
  settings, docs) must use the sanitized form. Matching the dotted form silently
  never fires; this exact bug is what killed the old hooks.
- `promoteMessage` is a format string taking (count, threshold, learningsDir).
  It once referenced a `rivet.context-learnings-list` tool that does not exist;
  when editing nudge copy, only name tools that appear in `handleToolsList`.
