---
tags: [capabilities, registry, executor, safety, gating, tools]
owner: djtouchette
last_reviewed: 2026-12-28
related_paths:
  - "internal/capabilities/**"
  - "internal/cli/project.go"
  - "internal/config/**"
  - "internal/policy/**"
---

# Capabilities

Source: `internal/capabilities/`

<!-- rivet:structure -->
## Structure

_Generated from the code by `rivet context refresh`. Edits here are overwritten._

- **Depends on:** no other domain
- **Used by:** cli, mcp

`internal/capabilities/`

- `builtins.go`: `BuiltinGroups`, `BuiltinsFor`, `Builtins`
- `executor.go`: `Result`, `InProcessRunner`, `Executor`, `NewExecutor`
- `manifest.go`: `Manifest`, `ManifestCap`, `DefaultManifestPath`, `LoadManifest`, `LoadManifestOrNil`, `StarterManifest`, …
- `registry.go`: `SafetyLevel`, `CapabilityKind`, `Param`, `Capability`, `Registry`, `NewRegistry`, …

`internal/config/`

- `config.go`: `Config`, `ContextConfig`, `IntentConfig`, `ToolsConfig`, `ProjectCLIConfig`, `PolicyDef`, …

`internal/policy/`

- `policy.go`: `Rule`, `Match`, `Violation`, `EnvLookup`, `Check`, `FormatViolations`, …
<!-- /rivet:structure -->

## High-risk files

- `internal/capabilities/builtins.go` — fan-in: 13, churn: 11, score: 0.54
- `internal/capabilities/executor.go` — fan-in: 13, churn: 3, score: 0.15
- `internal/capabilities/manifest.go` — fan-in: 13, churn: 3, score: 0.15
- `internal/capabilities/registry.go` — fan-in: 13, churn: 2, score: 0.10

## Overview

The registry of everything rivet can *do*, and the machinery that runs it. A
capability is data: name, description, `Command` slice, output format, safety
level, optional typed params. Three sources feed the registry, in increasing
precedence: built-ins, `.rivet/capabilities.yaml` (manifest), then `capabilities:`
in `.rivet/config.yaml`. Later sources `Override` earlier ones by name.

## Key modules

- `builtins.go` — the built-in capability declarations plus `BuiltinGroups`/`BuiltinsFor`
- `registry.go` — registration, lookup, `Override`
- `executor.go` — dispatch to in-process runner or `os/exec`, safety enforcement
- `manifest.go` — `.rivet/capabilities.yaml` parsing into capabilities
- `internal/cli/project.go` — `buildRegistry`, `builtinGroupsFor`, `schemaInUse`, `vaultyInUse`

## Failure modes

- `SafetyLevelDangerous` capabilities return `ErrDangerousNoApprove` unless
  `approved` is true. Approval comes from `buildArgsFromParams` in the MCP layer
  or `--approve` on the CLI. Policy rules are checked *before* execution by the
  two callers — the MCP server and `rivet project run` — not in the executor, so
  a new caller of `RunCapability` has to check policy itself. `rivet run` is a
  raw passthrough and applies neither safety nor policy.
- Config capability errors warn on stderr and skip the offending entry rather
  than failing startup, so a typo'd capability is missing, not broken.
- **The manifest is more lenient, and not in a safe direction.** A missing or
  misspelled `safety:` in `.rivet/capabilities.yaml` becomes `safe` with no
  warning (`ToCapabilities`), and a manifest that doesn't parse is ignored
  without one (`LoadManifestOrNil`). Only discovery defaults to `dangerous`; see
  [[projectcli]].
- `requires_approval` is parsed from config and copied onto the capability, but
  nothing reads it. Use `safety: dangerous` to force approval.

## Gotchas

- **Built-ins are gated on config.** `buildRegistry` calls
  `BuiltinsFor(builtinGroupsFor(cfg))`, which filters by name prefix. A bare
  project registers 4 tools (`witness.*`); the 12 `schema.*`
  and 6 `vaulty.*` only appear when in use. The reason is context economy —
  every tool definition costs window in *every* session, so dead Postgres tools
  in a project with no database are pure overhead. `Builtins()` still returns
  the unfiltered set and is the source of truth for tests.
- `witness.*` is structurally ungated — `BuiltinGroups` has no field for it.
  It needs no configuration.
- **`tools:` in config is tri-state.** `*bool` where nil = auto-detect (the
  default), true = force on, false = force off. The force-on case matters for
  bootstrapping a first vault, since `vaulty init` is interactive and must run
  before any vault exists for auto-detection to see.
- **Schema config is parsed by a different package.** `internal/config.Config`
  has **no** `Schema` field. The `schema:` section of the same YAML file is read
  separately by `internal/schema/config.Load()`. Looking for schema settings on
  the main config struct and concluding they don't exist is an easy wrong turn.
- `buildRegistry` is shared by `serve`, `inspect`, `policy`, `sync` and `project`, so
  gating affects all of them. That's intended: `rivet inspect capabilities`
  should report what Claude actually gets, not a superset.
- Dispatch is keyed on `Command[0]`, so a capability named `witness.anything` with
  `Command: ["witness", ...]` routes in-process automatically. See
  [[tool-embedding]].
