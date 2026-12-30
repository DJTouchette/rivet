---
tags: [recon, witness, vaulty, embedding, composition, capabilities, adapters, cache]
owner: djtouchette
last_reviewed: 2026-12-30
related_paths:
  - "internal/recon/**"
  - "internal/witness/**"
  - "internal/vaulty/**"
  - "scripts/**"
  - "internal/capabilities/executor.go"
  - "internal/cli/serve.go"
---

# Sibling Tool Embedding

How rivet composes recon, witness and vaulty. Read this before changing
anything about how a sibling tool is invoked.

## Overview

Three sibling tools live in their own repos and are compiled into rivet. Recon is embedded but not exposed: it
has no capabilities, runner or CLI command. It indexes the repo for witness,
`rivet context scaffold` and code docs, which call `recon.Run` directly.
Structure tracking uses recon's *library* (`internal/recon/codefiles.go`),
because the CLI never prints the import graph. It indexes from scratch, not
through the shared cache, and keeps the result in `codefiles.json` in the cache
directory until a file changes. Before the current pin recon's refresh left stale
edges, so a warm cache disagreed with CI; recon now tests that a refresh equals a
cold build, so reading the shared cache here would be safe.

Each exports its cobra root command
from `<sibling>/pkg/embedded`. Rivet wraps that in a ~35-line adapter
(`internal/{recon,witness}/*.go`) that swaps stdout/stderr for buffers,
sets `SilenceErrors`/`SilenceUsage`, and returns
`(stdout, stderr, exitCode, err)`. The adapters register as `InProcessRunner`s
in `newExecutor` (`internal/cli/project.go`), keyed by the **first element of a capability's
`Command` slice**:

    exec.RegisterInProcess("witness", witness.Run)

`internal/capabilities/builtins.go` then declares capabilities as plain data
(`Command: []string{"witness", "select"}`). `Executor.RunCapability` checks
`cap.Builtin`, looks up `Command[0]` in the runner map, and calls in-process;
anything unmatched falls through to `os/exec`. A user's project-CLI capability
from `.rivet/capabilities.yaml` and a built-in witness tool therefore travel the
identical code path — the only difference is whether a runner is registered for
that prefix.

Vaulty is embedded too, but its adapter re-runs the rivet binary as
`rivet vaulty <args>` in a child process. Its commands use `fmt.Print`,
`os.Stdin` and `os.Exit` directly, which the buffers can't intercept; in-process
they wrote over the MCP stream and could end the server. Don't move it back
in-process unless vaulty stops doing all three.

## Key modules

- `internal/{recon,witness}/*.go` — the buffering adapters
- `internal/vaulty/vaulty.go` — the child-process adapter; refuses `--reveal` on any export
- `internal/capabilities/executor.go` — `Command[0]` dispatch to in-process vs `os/exec`
- `internal/capabilities/builtins.go` — capability declarations (data, not code)
- `internal/cli/project.go` — `newExecutor`, where runners are registered
- `internal/cli/{witness,vaulty}.go` — same commands re-parented as `rivet <tool>` CLI subtrees

## Failure modes

- The Witness adapter preserves test-runner exit codes via the exported
  `embedded.TestsFailed` error (available since v0.5.0).
  Its regression test verifies exit 17. Other Witness errors return 1 with an explanation.
  Older installed Rivet builds may still flatten these codes; changing source
  does not update a running binary. The Recon adapter still flattens its errors to 1;
  Vaulty passes the child's exit code through.
- `SilenceErrors` means **nothing prints `cmd.Execute()`'s error** — it is not
  in the stderr buffer either, because cobra never wrote it there. The witness
  adapter appends it explicitly; `internal/recon` still
  drops it, so a failure there arrives as an exit code with no reason.
  An unexplained `exit code: 1` next to an empty stdout reads to an agent as
  "there was nothing to do".
- Sibling tools are consumed as **tagged module versions**, not `replace`
  directives (dropped in commit `9f908f5`). A change in `../recon` does nothing
  here until `go.mod` points at a version that contains it. Editing the sibling repo and
  expecting rivet to pick it up is the most common wasted hour.

## Current Witness pin

Rivet embeds a pseudo-version of Witness: v0.7.0 plus the fix that links tests
added after the first index and finds the tests of deleted files. Repin to the
tag once witness is released. Structured `select --format plan` output carries
argv/cwd, status, coverage and diagnostics; it is available through CLI and MCP.
Local Cargo patches widen to every discovered Cargo suite, including workspace
and package commands, so execution can repeat packages. Unsupported overrides,
excluded targets, compound JS wrappers and external MSBuild imports remain
incomplete/unknown and refuse runnable output. Planning does not launch a runner
or package manager. Explicit suite mappings cover conventions outside static
discovery; ambient Cargo configuration and external graphs remain outside it.

C# plans can narrow `dotnet test` to the affected classes with
`--filter "FullyQualifiedName~A|FullyQualifiedName~B"`. Those plans report
`coverage: selection` rather than `suites`; `selection` means some tests in an
affected project were deliberately left out. When narrowing isn't safe the whole
project runs and the command's `reason` says why. Rivet passes the plan through
without reading `coverage`, so new values need no code here. The `|` is quoted in
`witness.run` output; `internal/witness/dotnet_filter_test.go` runs the line
through `sh` to prove it.

## Gotchas

- **Witness fails closed, and the capability descriptions are the only place
  the agent learns that.** `witness select --format exec` prints **one command
  per line** (a polyglot repo yields several — running only the first reports a
  pass for tests that never ran), and exits non-zero with no command rather than
  invent an invocation for a language it has no runner for. None of that is
  visible in the `Command` slice, so `internal/capabilities/builtins.go` has to
  spell it out; trimming those descriptions for brevity re-introduces the false
  green.
- **The descriptions must be true of the PINNED witness, not of `../witness`.**
  `internal/witness.PinnedVersion` names the tagged version `go.mod` embeds.
  Advertising a flag the pinned build rejects (`--fallback`, `--require-coverage`
  and `--signals` are v0.5.0) hands the agent an invocation that exits 1 as an
  unknown flag — and, worse, a rule phrased as *"an empty `tests[]` is safe when
  `summary.unmapped` is empty"* evaluates to "safe" on **every** run against a
  build with no `summary.unmapped`, inverting fail-closed advice into a
  fail-open rule. State the default instead: an empty selection is unproven.
  `internal/witness/pin_test.go` checks both — the pin against `go.mod`, and
  every flag the descriptions name against the embedded binary's own `--help`.
- **recon and witness share one cache.** Both adapters inject
  `--cache-dir <recon.CacheDir()>` before the caller's args. Witness's
  dependency-graph scoring *is* recon's index; it does not build its own. A
  project gets one `.rivet/`, not four dot-directories. The cache (`recon.db`)
  is derived and gitignored.

  `CacheDir()` returns an **absolute** `<cwd>/.rivet/recon`, and that is load
  bearing: the two tools resolve a *relative* `--cache-dir` differently — recon
  against the process's working directory, witness (v0.5.0 onward) against the
  git repository root. Run rivet from a subdirectory with a relative path and
  the one-cache guarantee silently becomes two full indexes. Anchored at the
  cwd rather than the repo root because that is where recon *analyses*; the
  practical consequence is that rivet still wants to be run from the project
  root, and running it from a subdirectory builds a second (self-consistent)
  cache there. `internal/witness/cache_test.go` asserts the adapters land in one
  directory.
- `serve.go` calls `rivetctx.LoadCodeDocs(recon.Run)` at startup, so recon
  *feeds* the context system by extracting `rivet:context`
  comments and `.context/` sidecars. This doubles as cache warming, which is why
  the first tool call is fast.
- Adding a new sibling tool is three steps: export `<sibling>/pkg/embedded`, add an
  adapter, register the runner. Do **not** also add a bespoke code path in the
  MCP server — the capability registry already handles it.
