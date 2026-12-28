# Rivet

Your AI coding agent is smart. It's also completely clueless about your project.

It doesn't know that a critical retry workflow is split across two services. It doesn't know that a database trigger fires two queries and will absolutely ruin your day if you touch it wrong. It doesn't know your team's conventions, your pain points, or that one migration script that must never run on Tuesdays.

So it improvises. It guesses at SQL. It greps around hoping to stumble on the right file. It reinvents your deploy script from scratch every single time.

Rivet fixes this.

## What It Actually Does

Rivet is an MCP server that sits between Claude Code and your project. It gives the AI what it can't get by reading the code:

1. **Business rules** the code must keep, ratified by you and enforced in CI
2. **Domain knowledge** that persists across sessions and improves over time
3. **Real tools** instead of shell improvisation
4. **Guardrails** so it doesn't do something profoundly stupid at 2am

It doesn't search your code. Agents already do that well. What they can't find by searching is what the business decided, and that's the part Rivet holds.

The domain knowledge isn't static docs you write once and forget. It's a living system. Claude learns things while working, writes them down in the right place, and the next session starts smarter. The docs grow, get pruned when they're too long, and self-organize over time.

You seed it once. After that, it maintains itself.

## Quick Start

```bash
# Install rivet and its friends
go install github.com/djtouchette/rivet/cmd/rivet@latest
go install github.com/djtouchette/witness/cmd/witness@latest
go install github.com/djtouchette/vaulty/cmd/vaulty@latest
go install github.com/djtouchette/rally/cmd/rally@latest

# Initialize in your project
cd your-project
rivet init

# Let Claude scaffold context docs from your codebase
# (run this inside Claude Code)
/rivet-setup
```

That's it. Open Claude Code and the MCP server starts automatically. Claude now has project-aware tools, your domain knowledge, and a feedback loop that gets smarter with use.

## Business Rules (Intent)

This is the heart of Rivet: the business rules your code must keep, written down where agents and CI both hold the code to them.

Context docs (below) are **descriptive**: they explain the code. When the code and a domain doc disagree, the doc is what's out of date. Intent docs are the **prescriptive** tier, the business rules the code is judged against. When the code and an intent rule disagree, the code is the defect, or the business changed its mind. Only a person decides which.

```
.rivet/intent/
  domains/<domain>.md        ← rules for one domain (billing, orders)
  cross-cutting/<topic>.md   ← rules that apply everywhere (money, privacy)
  proposals/                 ← agent-drafted rule changes, never loaded
                               until a person approves them
```

Each rule is a bullet with a stable ID. The section it sits under decides how strictly it's held: breaking an **invariant** is a defect, while a **policy** is a business decision that may change.

```markdown
---
tags: [billing, invoice, dunning]
owner: finance
last_ratified: 2026-10-01      # when a person last confirmed these
prefix: BIL                    # every rule ID must use it
# related_paths: inherited from .rivet/context/domains/billing.md unless set
---

# Billing — intent

## Invariants
- **BIL-001** An issued invoice is never edited; corrections are credit notes.
  why: tax law requires an immutable audit trail

## Policies
- **BIL-010** Dunning reminders start 14 days after the due date.
  why: finance's collection policy
- **BIL-011** Invoices over 10,000 EUR need a second approver.
  why: fraud control
  enforced: manual — finance ops approve in the ERP

## Retired
- ~~**BIL-003**~~ Invoices are emailed as PDFs.   ← kept so the ID is never reused
```

Code and tests point at the rule they enforce with a marker comment in any language. A marker in a test file means the test proves the rule holds:

```go
// rivet:intent BIL-001
if inv.Issued { return ErrIssued }
```

```ts
// rivet:intent BIL-001, BIL-002 — totals reconcile after edits
test("issued invoices are immutable", ...)
```

**CI enforces it.** `rivet intent check` (and the existing `rivet context lint`) fails when:

- an invariant has no marker anywhere
- a marker names a rule that doesn't exist, or one that was retired
- two rules share an ID

Untested invariants and unmarked policies are warnings, which `--strict` also fails on. A known gap can be declared with `enforced: pending`, which downgrades it to a warning, so adopting intent in an existing codebase doesn't have to block the build on day one. Markers are found with `git grep`, so untracked files count and gitignored ones don't. Markdown, `.rivet/`, `testdata/`, `node_modules/` and `vendor/` are never scanned; add more globs with `intent.exclude` in config.

**Agents see rules as requirements.** `rivet.context-recommend` lists matching rules first, in their own section, ahead of the descriptive docs. `rivet.intent` answers four questions: which rules govern this file (`path`), what one rule says and where it's enforced (`id`), which rules are relevant to a task (`query`), and which rules my change touches (`changes`/`since`/`staged`).

**Agents write rules; people ratify them.** An agent can add, amend or retire a rule. It does that with `rivet.intent-propose`, never by editing `.rivet/intent/`. The tool writes a complete, ready-to-apply draft to `.rivet/intent/proposals/`: the rule text, its class, the business reason, and the next free ID. Nothing in that folder is loaded as a rule.

When you want it applied, the agent calls `rivet.intent-approve`. Rivet then asks **you** directly through MCP elicitation: Claude Code or Codex shows a confirmation prompt with the exact diff to the intent doc, and you answer yes or no. The prompt goes from the server to you, so the model never sees or answers it, and nothing the agent passes can approve on your behalf. A client that can't show such a prompt is refused rather than approved silently. There is deliberately no command-line approve, because anything a shell can run, an agent can run.

```bash
rivet intent proposals                       # what's waiting
rivet intent review add-bil-012-46d767       # the exact diff to the intent doc
rivet intent reject add-bil-012-46d767 --reason "covered by BIL-001"
# to approve: ask the agent; you confirm in your client's prompt
```

- **You can change the wording first.** Edit the proposal file before approving, and approval applies what the file says at that moment.
- **Approval won't overwrite a newer decision.** It refuses a draft written against a rule that has changed since, before you're even prompted. It also refuses if the doc was edited between your review and your approval.
- **Approving records it.** It writes the doc, sets `last_ratified`, and archives the proposal in `proposals/archive/` with your git identity and the client you confirmed in. Rejecting archives it with your reason.
- **Unreviewed drafts are visible in CI.** Pending proposals show as `open-proposal` warnings, so `--strict` CI fails on a branch carrying drafts nobody has decided on.
- **An approved rule is enforced from then on.** A newly approved invariant fails the check until code and tests are marked as enforcing it.
- **It works in Codex too.** Verified against Codex 0.160.1:
  - In the interactive TUI, Codex first asks you to allow the `rivet.intent-approve` call. It then shows Rivet's form (the diff plus an approve question), and your answer goes back to Rivet.
  - `codex exec` refuses the call outright, because its approval policy is "never".
  - With `--dangerously-bypass-approvals-and-sandbox`, Codex declines Rivet's prompt, because nobody is there to answer it.

  Rivet's read-only tools (`rivet.intent`, `rivet.context-*`, witness) carry MCP's `readOnlyHint`, so they run under `codex exec`, which otherwise refuses every MCP call.
- **It doesn't stop direct file edits.** An agent with file access can still edit `.rivet/intent/` directly, as can anyone. Protect that path with code review, for example a `CODEOWNERS` entry for `.rivet/intent/`.

**Diff-aware test selection.** `rivet intent affected` (or `--since main`, or `--staged`) lists every rule a change touches: rules marked in changed files, rules whose doc governs a changed file, markers added or removed, and edits to the rule text itself (with before and after). It also lists the tests marked for those rules. When witness selects tests over MCP, the same list is added as a second content block, so the tests that prove a business rule still holds get run even when no import graph connects them to the change.

```bash
rivet intent scaffold billing          # skeleton with Invariants/Policies/Retired
rivet intent check                     # coverage table; non-zero exit on errors
rivet intent for services/billing/invoice.go
rivet intent show BIL-001              # the rule, plus where it's enforced and tested
rivet intent affected --since main     # rules this branch touches + their tests
rivet intent proposals                 # agent-drafted changes waiting on you
```

## The Context System

Rules say what the code must do. Context docs explain how it does it, and what bites.

They live in `.rivet/context/` and come in three flavors:

```
.rivet/context/
  domains/         ← business areas (orders, auth, scheduling)
  modules/         ← technical subsystems (search, data-sync)
  paradigms/       ← cross-cutting patterns (caching, event handling)
```

Each doc has frontmatter linking it to relevant files and tags:

```markdown
---
tags: [orders, invoicing, retries]
related_paths:
  - backend/Handlers/Workflow/**
  - clients/web/src/pages/Invoices/**
---

# Orders & Invoicing

## Overview
Handles invoice generation, retry logic, and failure handling...

## Failure modes
- Retries stop silently after the third attempt. Nothing alerts.

## Gotchas
- Retry logic is split between the scheduler and the adapter
- Status names in the DB don't match the API. Obviously.
```

Context docs are the **curated** tier: deliberately edited, kept short, reviewed. Claude doesn't scribble in them mid-task — raw findings land in a separate capture layer and get promoted in later, on purpose. That's [the feedback loop](#the-feedback-loop).

Context docs are exposed as MCP resources, so Claude can pull the right domain knowledge before making changes. The recommendation engine scores docs by tag matches, file path globs, and keyword relevance, so Claude doesn't have to guess which context to read.

Recommend returns content, not just names. Below the ranked docs it quotes the passages that best match the query (a bullet or paragraph, labelled with its document and heading path) within a token budget (`--budget`, default 6000). Body text is scored section by section, so a short doc whose one section states the answer is not outranked by a 70 KB doc that mentions every query word somewhere.

`context show` never returns more than 8000 tokens. A larger doc returns its outline (headings with sizes) and the opening sections, and says how to get the rest: `--section "<heading>"` for one section with its subsections, `--page N` to page through. The MCP tool takes the same `section` and `page` arguments. A whole large doc used to overflow Claude Code's tool-output limit, or lose its middle to Codex's head-and-tail truncation.

### Linking Docs Together

Docs cross-reference each other with `[[doc-name]]`, the same syntax Obsidian uses. An alias works too: `[[payment-retry|the retry scheduler]]`.

```markdown
Retries are owned by the scheduler — see [[payment-retry]] before changing this.
```

`rivet context show` and `rivet.context-show` append the resolved links to whatever they print, so a reader gets the names to look up next and an agent gets the exact argument to pass. Links inside code fences and backticks are ignored, so documenting the syntax doesn't create a dependency on a doc named `example`.

`rivet context lint` validates every link. A typo'd `[[link]]` is otherwise invisible, because plain markdown renders it as literal text.

### Keeping Docs Honest

`rivet context lint` is the thing that stops a context doc from quietly becoming a lie. It checks curated docs for missing tags, paths, owner and review date; runbooks for triggers, owner and a `last_tested` that isn't ancient; and every doc for placeholder sections left unfilled, backtick-quoted paths that no longer exist, broken `[[links]]`, and two docs sharing a name (which makes lookup ambiguous). It also holds each [Structure section](#structure-tracking) to the code.

It also flags **untagged themes** — a subject the body dwells on that no tag covers. Tags are how retrieval learns what a doc is about, and they're the part nobody re-reads: prose gets rewritten, frontmatter gets written once. A doc drifts until it's genuinely about something its tags never mention, and then it simply stops being findable by that thing. Running this on rivet's own docs turned up a schema doc that said "snapshot" thirteen times and never tagged it. Wiki docs are free-form and often imported, so only the universal rules apply. Code-extracted docs are exempt from frontmatter rules — a `rivet:context` comment has nowhere to put an owner.

It exits non-zero on errors, or on anything at all with `--strict`, so it belongs in CI:

```yaml
- run: rivet context lint --strict
```

Rivet runs exactly that on itself.

### Context Docs in the Code Itself

Some context belongs next to the line it's about. Two in-repo forms feed the same retrieval engine, extracted deterministically:

**`rivet:context` comments** — in any of 25+ languages. A marked comment directly above a declaration attaches to that symbol; `rivet:context(SymbolName)` attaches explicitly; otherwise it's file-level.

```go
// rivet:context
// Never call this inside a transaction — the retry
// scheduler owns rollback.
func ProcessPayment(o Order) error {
```

**`.context/` sidecar markdown** — one doc per source file, named after it:

```
src/orders/
  handler.go
  .context/
    handler.md      ← context doc for handler.go
```

These show up in `rivet.context-recommend` (weighted just below curated context docs, above wiki) and as `rivet://code/...` resources.

### Structure Tracking

A domain doc has two halves. People write what the code can't tell you: the overview, failure modes, gotchas. Rivet writes the rest, the part that goes stale fastest. Each doc in `.rivet/context/domains/` carries a generated section:

```markdown
<!-- rivet:structure -->
## Structure

_Generated from the code by `rivet context refresh`. Edits here are overwritten._

- **Depends on:** customers, payments
- **Used by:** api

`src/orders/`

- `handler.go`: `Handler`, `NewHandler`
- `repo.go`: `Repo`, `Order`
<!-- /rivet:structure -->
```

- **`rivet context refresh`** rewrites that section from the code, in every domain doc or just the ones you name. Nothing outside the markers changes, and `last_reviewed` is left alone.
- **`rivet context lint`** fails when a section no longer matches the code, and warns about directories no domain or module doc covers. The checks start once any domain doc has the section, so upgrading won't break your CI.
- **`rivet.map`** (or `rivet context map`) shows every domain at once: where it lives, what it depends on, what uses it, and what nobody has claimed. It reads the code on each call; on a project with thousands of files that changed since the last full index, it answers from a quicker index and says its connections may lag.

A domain owns the files its `related_paths` cover. When two docs cover a file, the more specific directory wins; naming a single file marks it as related without taking it from the domain that covers its directory. Tests, vendored code and generated code are left out. Keep anything else out with `context.structure_ignore` in `.rivet/config.yaml`.

Dependencies come from imports, so two domains that only meet over HTTP, a queue or a shared table won't show as connected. Where some imports can't be resolved, the section says so.

### Semantic Retrieval (optional)

By default, recommendation is **lexical** — it matches on shared words, tags, and paths. That misses conceptually-related docs that don't share vocabulary ("how do I authenticate" vs. a doc titled "OAuth setup"). Turn on **semantic retrieval** to add an embedding-based signal on top of the lexical ones. It's purely additive: with nothing configured, behavior is unchanged.

**Fastest path** — works with the stock binary, nothing leaves the box:

```bash
ollama serve &                           # if it isn't already running
ollama pull nomic-embed-text             # the daemon alone is not enough
export RIVET_EMBED_BACKEND=ollama
rivet context index                      # embeds docs into .rivet/embeddings/
rivet doctor | grep semantic             # confirms the backend actually answers
```

Measured on a 13k-file C# repo, this is worth most on exactly the queries lexical handles worst — the ones you ask before you know the codebase's vocabulary:

| Query | Lexical | Semantic |
|---|---|---|
| "what happens when a lab result comes back" | 0.21 | 0.46 |
| "where does the nightly billing run start" | 0.21 | 0.45 |
| "how do we stop a certificate being issued twice" | 0.16 | 0.41 |

**Backends** (set via environment — the API key is a human/CI concern, never an MCP tool argument, so the agent gets retrieval, not the credential):

| Variable | Meaning |
|---|---|
| `RIVET_EMBED_BACKEND` | `ollama` \| `openai` \| `onnx` (unset = disabled) |
| `RIVET_EMBED_MODEL` | model name, or path to a local ONNX model dir |
| `RIVET_EMBED_BASE_URL` | override API/daemon base URL |
| `RIVET_EMBED_API_KEY` | bearer token for an HTTP API |

- **`ollama`** — local [Ollama](https://ollama.com) daemon (`nomic-embed-text`). No keys, no egress, no build. Needs the daemon running *and* the model pulled.
- **`openai`** — OpenAI or any OpenAI-compatible `/v1/embeddings` endpoint (`text-embedding-3-small`). Embedding a corpus costs pennies, but text leaves the box.
- **`onnx`** — bundled local model, fully offline with no daemon at all. Built with `-tags onnx`; needs the ONNX Runtime library and a model dir (`model.onnx` + `vocab.txt`, e.g. `bge-small-en-v1.5`). The default build falls back to lexical if it's absent.

`rivet context index` writes a deterministic, **git-committable** cache (`.rivet/embeddings/manifest.json` + `vectors.bin`) — commit it so retrieval works offline without re-embedding. Re-running only embeds new or changed content; switching models invalidates the cache automatically. Long docs (a wiki) are chunked into overlapping passages, and a doc scores by its best-matching chunk. At query time only the query is embedded (one tiny call); matched docs gain a `semantic-match` signal in the output.

**When it breaks, it says so.** A dead or misconfigured embedder never takes retrieval down — it falls back to lexical — but the fallback is announced rather than silent: `rivet context recommend` warns on stderr, the MCP response carries a caveat so the agent knows its ranking is degraded, and `rivet doctor` contacts the backend rather than trusting the env var. Two failures worth knowing about specifically: setting `RIVET_EMBED_BACKEND` in your shell does **not** reach the MCP server Claude Code spawns (put it in `.mcp.json`'s `"env"` block), and the cache key includes the base URL, so pointing `RIVET_EMBED_BASE_URL` at a different host invalidates every cached vector.

### Wiki & Runbooks

Context docs are the *curated, code-adjacent* tier — "what must I know to change this code safely?" Two more tiers cover the rest of what devs and agents need, and both feed the same retrieval engine (and semantic index):

**Wiki** (`.rivet/wiki/`) — free-form reference and narrative: onboarding, architecture, the "why" behind decisions. Point rivet at docs you already have instead of re-authoring them — set `wiki_paths` in `.rivet/config.yaml` to a `docs/**` tree or a checked-out Azure DevOps wiki (which is just a git repo of markdown):

```yaml
context:
  wiki_paths:
    - "../project.wiki/**"   # your team pulls the latest; rivet just reads it
    - "docs/**"
```

Wiki docs show up in `rivet.context-recommend`, ranked *below* curated context so they augment rather than outrank it.

**Runbooks** (`.rivet/runbooks/`) — actionable, trigger-keyed procedures: "what do I DO when X happens?" They have their own tool because they're reached deliberately, by symptom:

```bash
rivet runbook find payments are failing      # → the matching procedure, by trigger
rivet runbook list                            # what's covered
```

```markdown
---
title: Payment webhook backlog recovery
triggers: [payments failing, webhook queue backlog]   # ← how it's found
severity: high
owner: payments-team
last_tested: 2026-05-01                                # runbooks rot dangerously
---
## Steps  ## Verification  ## Rollback  ## Escalation
```

Agents get a matching `rivet.runbook` tool (find-by-symptom / list) — runbooks are **guidance**, so any commands in them run through the agent's normal, overseen tools, never auto-executed. An agent that works through a novel operational problem can draft a runbook (`rivet.runbook-draft` → `.rivet/runbooks/drafts/`), but a draft is **never retrievable until a human reviews and promotes it** (`rivet runbook promote`) — a wrong runbook followed under pressure is worse than none. `rivet context lint` flags runbooks missing `triggers`/`owner` or with a stale/absent `last_tested`.

`rivet init` ships a couple of starter runbooks for operating rivet itself — including **Enable semantic search**, a step-by-step setup an agent can find (`rivet.runbook find "set up embeddings"`) and follow on a fresh, lexical-only install to turn on the embeddings above, with a symptom→cause table for the ways it fails. Runbooks are yours to edit once written: `rivet update` never overwrites one you've changed, but it does tell you when your copy differs from the version rivet now ships.

### The Feedback Loop

This is where it gets interesting.

```
You start a task
    → Claude asks rivet which business rules govern the files involved
    → Reads the orders domain doc, finds the gotchas
    → Saves 10 minutes of blind exploration
    → Discovers something new during the task
    → Claude calls rivet.learn → one small file in .rivet/learnings/
    → The log accumulates entries
    → /rivet-promote-learnings reviews them, merges the good ones
      into context docs, archives the rest
    → Next session starts with better knowledge
```

Capture and curation are deliberately **two separate layers**, because they want opposite things. Capture should be cheap and always-available; curation should be picky.

**Capture — `.rivet/learnings/`.** One file per entry, named `YYYY-MM-DD-<slug>-<id>.md` — so two agents recording findings at the same moment never collide on a shared section. Claude writes them with `rivet.learn` (title and observation required, everything else optional); you write them with `rivet learnings add`:

```markdown
---
title: ServiceRenderedInsertTrigger fires 5 queries per insert
date: 2026-04-01
confidence: high
suggested_doc: orders            # a hint, not a decision
related_paths:
  - backend/Handlers/Workflow/**
promoted: false                  # ← the whole state machine
---

# ServiceRenderedInsertTrigger fires 5 queries per insert

## Observation
## Impact
## Recommendation
```

**Curation — `/rivet-promote-learnings`.** A separate, deliberate pass. It walks the active entries and decides, one by one: promote, merge with a sibling entry, or archive. Promoting means the content gets merged into the right context doc as a concise bullet and the entry is stamped `promoted: true` / `promoted_to: <doc>` (`rivet learnings promote <name> --to <doc> --archive`, which can also move the file into `.rivet/learnings/archive/`).

Not every learning earns permanence. Most don't. `promoted: true` is what keeps a reviewed entry from being re-litigated every session, and it's what the "your log is getting long" nudge counts against.

The context files are just markdown in `.rivet/context/`, and so is the learning log. You can read them, edit them, commit them. They're not magic. They're documentation that happens to maintain itself.

### The Nudging System

Rivet doesn't just provide tools. It shapes how Claude uses them. The instructions it sends on connect put the business rules first, and test selections come back with the rules your change touches.

**A learning log with a real backlog of un-promoted entries:** "Time to review. Run `/rivet-promote-learnings`."

It comes from the MCP server itself, and keeps the rhythm going: check the rules, investigate, record what you found, promote what mattered.

## MCP Support

`rivet serve` speaks MCP over stdio, in both of the protocol's eras from one process:

- **2026-07-28**, where every request carries its own version and capabilities. `rivet.intent-approve` asks you through an `input_required` result.
- **2025-11-25, 2025-06-18, 2025-03-26 and 2024-11-05**, negotiated through `initialize`. Approval uses `elicitation/create`, which needs 2025-06-18 or later.

The client picks; there is nothing to configure.

## Schema: Database Intelligence

Read-only database awareness for the live DB plus your migrations and application code.

- Connects over `database/sql` (pgx for Postgres, go-mssqldb for MSSQL) — only ever reads system catalogs and stats views
- Reconstructs a static schema from on-disk migrations when no DB is reachable
- Extracts SQL queries from C# (Dapper), Go (`database/sql`/sqlx/pgx), Python (psycopg/SQLAlchemy) and Node (pg/knex/prisma/tagged-template) sources
- Detects **unused** indexes from `pg_stat_user_indexes` / `sys.dm_db_index_usage_stats`
- Detects **redundant** indexes (column prefix of another index on the same table)
- Suggests **missing** indexes by combining engine hints (`sys.dm_db_missing_index_details`, pg_qualstats) with WHERE/JOIN/ORDER BY columns found in code
- Reports **coverage** — which queries hit which tables and whether their predicates land on an index

Configure connections in `.rivet/config.yaml`:

```yaml
schema:
  databases:
    - name: prod
      engine: postgres          # postgres | mssql
      host: db.example.com
      user: readonly
      password: ${SCHEMA_PW}
      database: production
      default: true
  migrations:
    dir: ./db/migrations
    dialect: postgres
  code_scan:
    roots: [./src, ./backend]
    languages: [csharp, go]      # optional filter
  cache:
    max_age: 24h                 # snapshots older than this get re-read
```

Catalog reads are cached to a local snapshot so repeated questions don't dial
your database. Snapshots expire after `max_age` (default 24h — DDL moves per
deploy, but index-usage counters drift continuously, and an "unused index"
verdict describing last week's traffic is worse than useless). Every command
tells you how old its snapshot is, and says so on stderr in JSON mode so stdout
stays parseable. If the database is unreachable and a snapshot exists, you get
the stale data with a warning rather than an error — schema questions are mostly
still answerable from old data. `rivet schema refresh` forces a re-read.

**Tools exposed via MCP:**

| Tool | What it does |
|------|-------------|
| `schema.overview` | Summary of configured databases + migration status |
| `schema.tables` | Tables with row estimates and sizes |
| `schema.describe` | Columns, indexes, FKs for one table |
| `schema.indexes-list` | Every index in a database |
| `schema.indexes-unused` | Indexes with zero reads (drop candidates) |
| `schema.indexes-redundant` | Indexes covered by another on the same table |
| `schema.indexes-missing` | Engine + code-analysis candidates to add |
| `schema.queries-extracted` | SQL statements found in app source |
| `schema.queries-slow` | Top expensive queries from the engine log |
| `schema.coverage` | Which predicates land on an index |
| `schema.migrations` | Static schema from SQL migration files |
| `schema.refresh` | Re-pull catalog snapshots from all databases |

## Witness: Test Selection

Smart test selection based on what actually changed.

- Maps changed files to relevant tests via the dependency graph
- Scores by distance: direct test > 1-hop import > 2-hop > co-change pattern
- Knows about Go, Elixir, Python, Ruby, Node, Rust, .NET test frameworks
- Stops traversing at high-fan-out boundaries so it doesn't suggest your entire test suite

**Tools exposed via MCP:**

| Tool | What it does |
|------|-------------|
| `witness.select` | Select tests for changed files (or auto-detect from git diff) |
| `witness.run` | Same as select, but returns the test commands to execute — **one per line** |
| `witness.staged` | Select tests for staged changes (pre-commit) |
| `witness.since` | Select tests since a git ref (PR review) |

Witness fails closed, and the tools inherit that. Four consequences worth knowing before you wire one into a gate:

- **`witness.run` returns one command per line, not one command.** A repo with an Elixir backend and a JS frontend answers with two; run every line and take the worst exit code. Running only the first reports a pass for tests that never ran. Check each line before running it — the runner at the front has to match the files behind it.
- **A refusal is a non-zero exit, not an empty answer.** When witness has no test runner for a language it prints nothing and exits 1 with the reason on stderr, rather than emit an invocation that looks right and tests nothing. Don't paper over it with a guess.
- **A narrowed C# run is not a whole-suite pass.** Where it is safe, witness limits `dotnet test` to the affected classes with `--filter`, and `--format plan` reports `coverage: selection` instead of `suites`. Run the line exactly as printed, quotes included.
- **An empty selection is never a green light on its own.** Treat it as unproven and run the full suite. When the JSON tools carry `summary.unmapped`, `summary.not_indexed` or `summary.analysis_error`, those name what specifically went unaccounted for — but their *absence* proves nothing, because an older embedded witness does not emit them at all.

> Witness is embedded as a **tagged module version** (`internal/witness.PinnedVersion`), not as a `replace` directive on the sibling checkout, so the capability descriptions describe what that build actually does. `internal/witness` has tests that check them against the embedded binary's own `--help`; read them before bumping the pin.

## Vaulty: Secrets Proxy

Secrets proxy for AI agents. The agent gets capabilities, not credentials.

- Injects auth headers, env vars, bearer tokens without exposing values
- Redacts secrets from all output (raw, base64, URL-encoded)
- Policy enforcement: this key can only talk to `api.vendor.com`
- Full audit trail of every request

Claude calls `vaulty.proxy` or `vaulty.exec` and never sees a raw secret.

## Rally: Ticket Sync

Your assigned tickets, synced into local markdown so Claude works from a real backlog instead of guessing what to do next.

- Pulls assigned work items from Jira, Linear, GitHub, and Asana into `.rally/tickets/*.md`
- Normalizes provider-specific statuses and priorities into one vocabulary
- Pin tickets to surface them as working context for the agent
- `start`/`done` push status back to the source system
- Tokens are brokered through Vaulty — never written to disk

```bash
rally connect jira            Authorize a provider (tokens go into Vaulty)
rally sync                    Pull assigned tickets to .rally/tickets/
rally next                    Highest-priority actionable ticket
rally start <id>              Mark in-progress, pin it, push status upstream
rally done <id>               Mark done and unpin
rally pinned                  List pinned tickets (working context)
```

## Which Tools You Actually Get

Not all of them, and that's deliberate. Every tool definition is context window spent in every session, before any work happens. Twelve database tools in a project with no database aren't just noise — every call would fail anyway.

So `witness.*` is always on: it needs no configuration and works in any git repo. `schema.*` and `vaulty.*` are registered only when rivet can see you're using them. A bare project gets 4 built-in tools instead of 22; rivet's own `rivet.*` context tools are there either way.

- **`schema.*` (12 tools)** appears once the `schema:` section of `.rivet/config.yaml` names something to read — a database, a migrations dir, or a code-scan root.
- **`vaulty.*` (6 tools)** appears once a vault exists: `./vaulty.{toml,yaml,yml}`, `.vaulty/`, or `~/.config/vaulty/`.

Detection is a default, not a verdict. The `tools:` section overrides it in either direction:

```yaml
tools:
  schema: true     # force on
  vaulty: false    # force off — omit a key entirely to auto-detect
```

Forcing `vaulty: true` is the common case: creating the first vault is a human step (`rivet vaulty init`), so on a fresh project the tools would otherwise stay hidden until after you've bootstrapped it.

## Safety Levels

Every capability has a classification:

| Level | What happens | Examples |
|-------|-------------|----------|
| `safe` | Runs automatically | Queries, searches, diagnostics |
| `guarded` | Environment checks first | Cache refresh, seed data, codegen |
| `dangerous` | Explicit approval required | Migrations, deploys, backfills |

Policies can also block dangerous operations in specific environments:

```yaml
policies:
  - name: no-dangerous-in-ci
    match:
      safety: dangerous
    deny_env: [CI]
```

## Project CLI Integration

If your project has its own CLI (or you want to build one), Rivet can expose its commands as MCP tools:

```yaml
# .rivet/capabilities.yaml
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

Claude calls `db.revenue-summary` instead of writing SQL from vibes.

## Commands

```
rivet init                    Set up .rivet/, install skills and subagents
rivet update                  Add any missing Rivet files without overwriting config.yaml
rivet serve                   Start the MCP server (auto-started by Claude Code)
rivet sync                    Regenerate CLAUDE.md from your config and context
rivet doctor                  Check that everything's wired up correctly
rivet inspect capabilities    List what's registered and its safety level
rivet project run <cap>       Run a capability from the terminal
rivet run <args...>           Pass through to your registered project CLI
rivet context list            List context docs
rivet context show <name>     Read one (--section <heading>, --page N for large docs)
rivet context scaffold        Generate starter docs from your codebase
rivet context refresh         Rewrite each domain doc's Structure section from the code
rivet context map             Show the domains, where they live and how they connect
rivet context recommend <q>   "What context is relevant to this task?" (quotes the matching passages)
rivet context index           Precompute embeddings for semantic recommend (optional)
rivet runbook find <symptom>  Find the operational runbook for a symptom
rivet runbook list            List runbooks and their triggers
rivet runbook draft <title>   Draft a runbook for human review (--steps, --trigger)
rivet runbook promote <name>  Promote a reviewed draft into an active runbook
rivet context lint            Check docs for quality, staleness, and broken links
                              (--strict to fail on warnings too, for CI)
rivet intent scaffold <name>  Start an intent doc (--cross-cutting, --prefix)
rivet intent list             Intent docs and their rules
rivet intent show <doc|ID>    A doc, or one rule with where it's enforced
rivet intent check            Hold rules against rivet:intent markers (CI gate)
rivet intent for <path>       The business rules that govern a file
rivet intent affected         Rules a change touches + tests that verify them
                              (--since <ref>, --staged, or paths)
rivet intent proposals        Agent-drafted rule changes awaiting a person
rivet intent review <name>    The exact change a proposal makes to the doc
rivet intent reject <name>    Archive it unapplied (--reason)
                              (approve is MCP-only: you confirm in your client)
rivet learnings add <title>   Record a learning (--observation required)
rivet learnings list          Active (un-promoted) entries (--all, --json)
rivet learnings show <name>   Read one entry
rivet learnings promote <n>   Mark promoted into a doc (--to, --archive)
rivet policy status           Show active policies
rivet policy check <cap>      Evaluate policies against one capability
rivet schema overview         Configured databases + migration summary
rivet schema tables           List tables
rivet schema describe <tbl>   Columns, indexes, FKs for a table
rivet schema indexes unused   Indexes with zero reads
rivet schema indexes missing  Missing-index candidates (engine + code)
rivet schema refresh          Re-pull catalog snapshots
rivet project init-cli        Scaffold a starter project CLI
rivet project register-cli    Register your project CLI (--discover, --force)
rivet project commands        List project CLI commands
rivet project run <cap>       Run a registered capability
```

### Registering a Project CLI

`register-cli` takes a path in the repo or a bare command name resolved on PATH,
and asks it for its capabilities:

```bash
rivet project register-cli ./tools/projectcli/projectcli
rivet project register-cli mix --discover project.rivet_discover
```

`--discover` sets the argv appended to the command (default `rivet-discover`),
and is persisted, so you pass it once. It exists because not every CLI can host
a top-level subcommand — a Mix task lives inside the project's namespace.

Re-running refreshes what discovery legitimately owns: description, command and
output. Safety is only tightened, never loosened — if your CLI now reports a
looser level than the manifest, it's reported and skipped unless you pass
`--force`. Typed params you added by hand are never touched, and comments in
`.rivet/capabilities.yaml` survive.

## Claude Code Skills

Installed by `rivet init`, run them with `/` in Claude Code:

- **`/rivet-setup`** : Full onboarding. `rivet init`, scaffold, fill the placeholder docs, `rivet sync`.
- **`/rivet-fill-context`** : Fill out placeholder context docs from the code. Overview, key modules, failure modes, gotchas — written for an AI reader, 20-40 lines a doc.
- **`/rivet-promote-learnings`** : Work the learning log. Promote, merge, or archive each entry; update the target context docs; mark what was promoted.
- **`/rivet-compact-context`** : Curated layer only. Run `rivet context lint`, trim docs back under ~50 lines, delete gotchas that got fixed, bump `last_reviewed`. It'll point you at `/rivet-promote-learnings` if what you actually wanted was the log.

## Claude Code Agents

Installed by `rivet init` into `.claude/agents/`:

- **`rivet-explorer`**: A strictly read-only investigation subagent. Tool access is limited to Claude read tools plus read-only Rivet MCP tools.
- **`rivet-investigator`**: The same investigation workflow, but also allowed to call `rivet.learn` to record durable non-obvious findings to the learning log.

## Building

```bash
make build       # build to bin/rivet
make test        # run tests
make vet         # static analysis
make install     # go install
```

Requires Go 1.25+.

## The Philosophy

Three rules, in order:

> Prefer explicit project capabilities over ad hoc shell use.

> Deterministic facts first, AI judgment second.

> Context is a built-in primitive, not an afterthought.

The goal isn't to make the AI more autonomous. It's to make it less ignorant.

## License

MIT
