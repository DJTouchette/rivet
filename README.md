# Rivet

Rivet gives AI coding agents the things about your project they can't find by reading the code: the rules the business decided, the gotchas your team learned, and safe commands for real tasks.

It is an MCP server for Claude Code and Codex, plus a CLI for you and your CI. Everything it knows is markdown and YAML in `.rivet/`, reviewed and versioned with your code.

| You get | What it does |
|---------|--------------|
| [Business rules](#business-rules) | Rules the code must keep, approved by people and checked in CI |
| [Context docs](#context-docs) | What an agent should know before touching an area |
| [Learnings](#learnings) | What agents discover, kept for the next session |
| [Test selection](#test-selection) | The tests a change needs |
| [Database schema](#database-schema) | Tables, indexes and queries, read-only |
| [Secrets](#secrets) | Using API keys without putting them in the agent's context |
| [Project commands](#project-commands) | Your own CLI, exposed as tools |

Rivet doesn't offer code search. Agents already do that well.

## Quick start

```bash
go install github.com/djtouchette/rivet/cmd/rivet@latest

cd your-project
rivet init
```

This needs Go 1.25+ and a C compiler (the code parsers use CGo). Prebuilt binaries for Linux, macOS and Windows are on the [releases page](https://github.com/djtouchette/rivet/releases). Test selection and secrets are built in, so there is nothing else to install.

`rivet init` sets up Claude Code by default, or whichever agent the project already uses. Choose with `--provider claude`, `codex` or `both`.

Then, in Claude Code, run:

```
/rivet-setup
```

It drafts context docs from your codebase. Review them, commit `.rivet/`, and run `rivet doctor` if anything seems off.

## Business rules

Rules live in `.rivet/intent/`. They are requirements: when the code and a rule disagree, the code is wrong unless a person says the rule changed.

```markdown
---
tags: [billing, invoice]
owner: finance
last_ratified: 2026-10-01
prefix: BIL
---

# Billing — intent

## Invariants
- **BIL-001** An issued invoice is never edited; corrections are credit notes.
  why: tax law requires an immutable audit trail

## Policies
- **BIL-010** Dunning reminders start 14 days after the due date.
  why: finance's collection policy
```

Breaking an **invariant** is a defect. A **policy** is a business decision that may change. Start a file with `rivet intent scaffold billing`.

Code that enforces a rule says so in a comment, and so does the test that proves it:

```go
// rivet:intent BIL-001
if inv.Issued {
	return ErrIssued
}
```

**In CI,** `rivet intent check` fails when an invariant has no marker, or when a marker names a rule that doesn't exist or was retired. Untested invariants are warnings; `--strict` fails on those too. When adopting rules in an existing codebase, `enforced: pending` marks a known gap so it doesn't block the build.

**While working,** agents look up the rules for a file before changing it. `rivet intent affected` lists the rules a change touches and the tests that prove them, and `witness.select` adds the same list to its answer.

### Agents propose, people approve

An agent can draft a new or changed rule, but the draft has no effect until you approve it. Rivet asks you directly, through a prompt in your MCP client that shows the exact diff. The agent can't see or answer that prompt, and a client that can't show one is refused. There is no command-line approve, because an agent could run it.

```bash
rivet intent proposals          # what's waiting
rivet intent review <name>      # the exact change
rivet intent reject <name> --reason "covered by BIL-001"
```

This doesn't stop an agent with file access from editing `.rivet/intent/` itself. Protect that path with code review, for example with a `CODEOWNERS` entry.

## Context docs

Context docs explain how the code works and what bites. They are short, curated markdown files:

```
.rivet/context/
  domains/      business areas (orders, auth)
  modules/      technical parts (search, sync)
  paradigms/    patterns used everywhere (caching, events)
```

```markdown
---
tags: [orders, invoicing, retries]
related_paths:
  - services/orders/**
---

# Orders

## Gotchas
- Retry logic is split between the scheduler and the adapter. See [[payment-retry]].
```

Given a task, `rivet.context-recommend` returns the rules that apply, then the best-matching docs with the passages that matter quoted. Long docs are returned by section or page, so they don't flood the context window.

**Docs are kept honest.** `rivet context lint` finds dead paths, broken `[[links]]`, unfilled placeholders, stale reviews, and topics missing from a doc's tags.

**Structure is generated.** `rivet context refresh` writes each domain's files, exported symbols and dependencies into its doc, and lint fails when that section falls behind the code. `rivet.map` shows every domain and how they connect. Dependencies come from imports, so links over HTTP, queues or shared tables don't appear.

**Notes can live in the code.** A `rivet:context` comment, or a file in a `.context/` folder beside the source, is included in recommendations:

```go
// rivet:context
// Never call this inside a transaction. The retry
// scheduler owns rollback.
func ProcessPayment(o Order) error {
```

### Wiki and runbooks

- **Wiki:** longer reference docs. Put them in `.rivet/wiki/`, or point `context.wiki_paths` at docs you already have. They rank below context docs.
- **Runbooks:** steps for "what do I do when X happens?", in `.rivet/runbooks/`, found by symptom with `rivet runbook find payments are failing`. Agents can draft one, but it can't be found until a person runs `rivet runbook promote`.

### Semantic search over docs (optional)

By default, docs are matched on words, tags and paths. Embeddings also find docs that use different words from the question:

```bash
ollama pull nomic-embed-text        # with the Ollama daemon running
export RIVET_EMBED_BACKEND=ollama
rivet context index                 # writes .rivet/embeddings/, safe to commit
rivet doctor                        # confirms the backend answers
```

| Variable | Meaning |
|----------|---------|
| `RIVET_EMBED_BACKEND` | `ollama`, `openai` (any compatible API; sends doc text to it) or `onnx` (needs a build with `-tags onnx`) |
| `RIVET_EMBED_MODEL` | Model name, or a local ONNX model directory |
| `RIVET_EMBED_BASE_URL` | A different API or daemon address |
| `RIVET_EMBED_API_KEY` | Key for an HTTP API |

Set these in the `env` block of `.mcp.json` as well, because the MCP server may not inherit your shell's variables. If the backend fails, Rivet falls back to word matching and says so.

## Learnings

When an agent finds something non-obvious, it records it with `rivet.learn`. Each entry is one small file in `.rivet/learnings/`, so parallel sessions don't collide.

Learnings aren't context docs yet. `/rivet-promote-learnings` reviews the log, merges what is worth keeping into the right doc, and archives the rest. Rivet reminds you when the log gets long.

## Test selection

[Witness](https://github.com/djtouchette/witness) is built in. It uses imports, test names and git history to find the tests for a change.

| Tool | Returns |
|------|---------|
| `witness.select` | Tests for the changed files, ranked |
| `witness.staged`, `witness.since` | The same for staged changes, or since a git ref |
| `witness.run` | The commands to run, one per line. **It doesn't run them** |

Run every line that `witness.run` returns. An empty result means nothing was selected, not that nothing needs testing, so run the full suite in that case.

In a shell, `rivet witness run` does run the tests.

## Database schema

Rivet reads your database's catalog and statistics, your migration files, and the SQL in your code. It never reads table data.

It can describe tables, find unused, redundant or missing indexes, list slow queries, and show which of your queries have an index behind them. It supports PostgreSQL and SQL Server, and works from migrations alone when there is no database to reach.

```yaml
# .rivet/config.yaml
schema:
  databases:
    - name: prod
      engine: postgres            # or mssql
      host: db.example.com
      user: readonly
      password: ${SCHEMA_PW}      # read from the environment
      database: production
      default: true
  migrations:
    dir: ./db/migrations
  code_scan:
    roots: [./src]                # C#, Go, Python and Node
```

Results are cached for 24 hours (`cache.max_age`), and every answer says how old it is. `rivet schema refresh` updates them now.

## Secrets

[Vaulty](https://github.com/djtouchette/vaulty) is built in. An agent can call an API or run a command with a secret, by name, without the value appearing in its context.

```bash
rivet vaulty init
rivet vaulty set STRIPE_KEY --domains api.stripe.com --commands stripe
rivet vaulty start
```

`vaulty.proxy` and `vaulty.exec` need that daemon running, and restarted after you add or change a secret. Policies limit where a secret can go, but a command run with a secret has its real value. Read [Vaulty's security notes](https://github.com/djtouchette/vaulty#security) before trusting it with anything important.

## Project commands

If your team has scripts for recurring jobs, expose them as tools so agents use those instead of improvising.

```bash
rivet project init-cli                        # scaffold a CLI (Go or Elixir)
rivet project register-cli ./bin/projectcli   # or register your own
```

A registered CLI lists its commands through a `rivet-discover` subcommand (or another name, with `--discover`). They are saved in `.rivet/capabilities.yaml`, where you can adjust them:

```yaml
cli: ./bin/projectcli
capabilities:
  - name: db.metrics-summary
    description: Read-only metrics summary
    command: [query, metrics-summary]
    output: json
    safety: safe
    params:
      - name: date_range
        type: string
        required: true
```

Registering again updates descriptions and commands. It never loosens a safety level unless you pass `--force`.

### Safety levels

| Level | Meaning |
|-------|---------|
| `safe` | Read-only |
| `guarded` | Changes something. The CLI prints a warning, and MCP clients are told it writes |
| `dangerous` | Refused unless the call explicitly approves it |

An agent can set that approval itself, so use your MCP client's permission prompts for anything that must have a person behind it. Policies block commands by environment:

```yaml
# .rivet/config.yaml
policies:
  - name: no-dangerous-in-ci
    match:
      safety: dangerous
    deny_env: [CI]
```

## Which tools appear

Tool definitions take up context in every session, so Rivet only registers the ones you can use.

| Tools | Count | Appear when |
|-------|-------|-------------|
| `rivet.*` | 10 | Always |
| `witness.*` | 4 | Always |
| `schema.*` | 12 | `schema:` is configured |
| `vaulty.*` | 6 | A vault exists |
| Your commands | | You register a project CLI |

To override detection:

```yaml
# .rivet/config.yaml
tools:
  schema: false
  vaulty: true
```

`rivet serve` speaks MCP over stdio and supports protocol versions from 2024-11-05 to 2026-07-28. Approving rules needs a client on 2025-06-18 or later that can show prompts.

## In CI

```yaml
- run: rivet context lint --strict    # docs, structure and rules
- run: rivet intent check --strict    # rules, with a coverage table
```

## CLI

| Command | Does |
|---------|------|
| `rivet init`, `rivet update` | Set up a project, or add files newer versions ship |
| `rivet sync` | Updates the Rivet section of `CLAUDE.md` or `AGENTS.md` |
| `rivet doctor` | Checks the setup |
| `rivet intent` | Business rules: `for`, `show`, `check`, `affected`, `proposals`, ... |
| `rivet context` | Context docs: `recommend`, `show`, `lint`, `refresh`, `map`, ... |
| `rivet learnings`, `rivet runbook` | The learning log and runbooks |
| `rivet witness`, `rivet schema`, `rivet vaulty` | The built-in tools |
| `rivet project`, `rivet run`, `rivet policy` | Project commands and policies |
| `rivet inspect capabilities` | Lists registered tools and their safety levels |
| `rivet serve` | The MCP server. Your agent starts this |

Every command has `--help`.

### Skills and agents

`rivet init` also adds four skills, and two subagents for Claude Code only:

| | |
|---|---|
| `/rivet-setup` | First-time setup, from scaffold to filled-in docs |
| `/rivet-fill-context` | Fills in scaffolded context docs from the code |
| `/rivet-promote-learnings` | Reviews the learning log |
| `/rivet-compact-context` | Trims docs that have grown long or stale |
| `rivet-explorer` | A read-only subagent for exploring the code |
| `rivet-investigator` | The same, but it can record learnings |

## How the packages fit together

```
recon ──► witness ──► rivet ◄── vaulty
  └─────────────────────▲
```

- **[Recon](https://github.com/djtouchette/recon)** indexes imports, tests and git history. It is a library here, and you never call it directly.
- **[Witness](https://github.com/djtouchette/witness)** turns that index into test selections. It also works on its own.
- **[Vaulty](https://github.com/djtouchette/vaulty)** holds secrets. It also works on its own.

All three are compiled into the `rivet` binary at versions pinned in `go.mod`, so upgrading Rivet upgrades them together.

## Development

```bash
make build     # bin/rivet
make test
make vet
make install
```

To take a new Recon release, move its version in Witness first, then move both here. `internal/witness.PinnedVersion` must match `go.mod`, and tests check the tool descriptions against the embedded Witness.

## License

MIT
