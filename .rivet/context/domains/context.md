---
tags: [context, retrieval, recommend, learnings, wiki, runbooks, embeddings, curated, weighting, scoring, intent, rules, markers]
owner: djtouchette
last_reviewed: 2026-10-09
related_paths:
  - "internal/context/**"
---

# Context

Source: `internal/context/`

<!-- rivet:structure -->
## Structure

_Generated from the code by `rivet context refresh`. Edits here are overwritten._

- **Depends on:** no other domain
- **Used by:** cli, mcp

`internal/context/`

- `intent.go`: `IntentScope`, `RuleClass`, `Rule`, `IsRuleID`, `LoadIntent`, `ParseRules`, …
- `intent_apply.go`: `ProposalPlan`, `ResolveIntentProposal`, `PlanProposal`, `ApplyProposalPlan`, `RejectIntentProposal`, `LineDiff`, …
- `intent_propose.go`: `NewIntentProposal`, `IntentProposal`, `RuleFingerprint`, `DefaultRulePrefix`, `NextRuleID`, `CreateIntentProposal`, …
- `intent_refs.go`: `RuleRef`, `ScanOptions`, `ScanRuleRefs`, `ScanRuleRefsAt`, `IsTestFile`, `MatchesAny`
- `intent_render.go`: `FormatRuleLine`, `FormatRuleDetail`, `FormatIntentSummary`, `FormatRulesForPath`, `FormatAffected`, `RecommendIntent`, …
- `learnings.go`: `LearningEntry`, `LoadLearnings`, `NewLearning`, `CreateLearning`, `MarkPromoted`, `ArchiveLearning`, …
- `recommend.go`: `Recommendation`, `Semantic`, `Option`, `WithSemantic`, `Recommend`, `LearningRecommendation`, …
- `structure.go`: `CodeFile`, `CodeIndex`, `CodeIndexer`, `SectionState`, `Structure`, `DomainStructure`, …
- and 13 more

`internal/context/semantic/`

- `chunk.go`
- `config_env.go`: `ConfigFromEnv`, `OpenScorer`
- `embedder.go`: `Vector`, `Embedder`, `Config`, `New`
- `http.go`
- `index.go`: `Indexable`, `IndexDocs`
- `onnx.go`: `EnvORTLib`
- `scorer.go`: `Scorer`, `NewScorer`
- `store.go`: `Store`, `HashText`, `OpenStore`
- and 1 more
<!-- /rivet:structure -->

## High-risk files

- `internal/context/recommend.go` — fan-in: 12, churn: 4, score: 0.89
- `internal/context/context.go` — fan-in: 12, churn: 4, score: 0.89
- `internal/context/lint.go` — fan-in: 12, churn: 3, score: 0.67
- `internal/context/runbook.go` — fan-in: 12, churn: 1, score: 0.22
- `internal/context/learnings.go` — fan-in: 12, churn: 1, score: 0.22
- `internal/context/codedocs.go` — fan-in: 12, churn: 1, score: 0.22

## Overview

The knowledge layer — the reason rivet exists. Five document tiers feed one
retrieval engine, all reduced to the same `Document` type distinguished by
`Kind`:

1. **Curated context** (`.rivet/context/{domains,modules,paradigms}`) — "what must
   I know to change this code safely?" Highest weight.
2. **Code-extracted** — `rivet:context` comments and `.context/` sidecars, pulled
   from recon's index at server startup. Just below curated.
3. **Wiki** (`.rivet/wiki/` or `wiki_paths`) — free-form narrative and reference.
   Down-weighted so it augments rather than outranks code-adjacent context.
4. **Runbooks** (`.rivet/runbooks/`) — trigger-keyed procedures, reached
   deliberately by symptom through their own tool rather than by ranking.

5. **Intent** (`.rivet/intent/`) — the prescriptive tier: business rules with
   stable IDs (BIL-001) that the code is judged against, not descriptions of
   it. Kept out of the ranked pool and shown in their own section, first.
   Held against `rivet:intent` marker comments in code and tests by
   `CheckIntent`, which `context lint` runs, so CI fails on an unmarked
   invariant or a marker naming an unknown or retired rule. See [[intent/context]]
   for the rules this tier itself must keep.

Separately, the **learning log** (`.rivet/learnings/*.md`) is capture, not
retrieval: one file per entry, `promoted: false` until a human-reviewed
promotion pass folds it into a curated doc.

## Key modules

- `recommend.go` — the scorer; lexical signals plus an optional semantic one
- `sections.go` — `SplitSections` (heading-delimited, tiles the body) and `SplitPassages` (one bullet or paragraph); the unit for body scoring, excerpts and show paging
- `excerpts.go` — `WithExcerpts`: BM25 over the top docs' passages, quoted under recommend within a token budget; `FormatRecommendations` shared by CLI and MCP
- `show.go` — `Show`: budgeted context-show (outline + page 1, `section`, `page`); the only path CLI and MCP use to print a doc
- `context.go` — `Document`, `Kind`, frontmatter loading
- `learnings.go` — `CreateLearning`, `CountActive`, `MarkPromoted`, `ArchiveLearning`
- `wiki.go`, `runbook.go`, `codedocs.go` — the other three tiers
- `semantic/` — embedding backends (onnx/ollama/openai) and the committable vector cache
- `structure.go` — which domain owns each file, the generated Structure section, its lint rules and the project map
- `lint.go` — staleness and quality checks, incl. runbook `last_tested`
- `links.go` — `[[wikilink]]` extraction, resolution and rendering
- `intent.go` — `LoadIntent`, `ParseRules` (section decides class), `LinkIntentDomains`, `governsPath`
- `intent_refs.go` — marker scan via `git grep` (worktree, index, or a rev); `IsTestFile`
- `intent_check.go` — `CheckIntent` coverage and the per-doc intent lint rules
- `intent_affected.go` — `Affected`: rules a diff touches, marker add/remove, rule-text diffs
- `intent_propose.go` — agent drafts (`NextRuleID`, base fingerprint), written where `LoadIntent` never reads
- `intent_apply.go` — the person's half: `PlanProposal` (exact edit + re-parse check), `ApplyProposalPlan`, `RejectIntentProposal`, archive

## Failure modes

- Every loader degrades to nil on error; the server starts with fewer tiers
  rather than failing. A malformed doc silently disappears from retrieval.
- If the embedder is unavailable, recommendation silently stays lexical. Silent
  is deliberate, but it means "semantic search isn't working" looks identical to
  "semantic search is off".
- Runbook drafts are **not retrievable** until promoted. A wrong runbook followed
  under pressure is worse than none, so the gate is intentional.

## Gotchas

- **Scoring and prose lint read `Document.Prose()`, not `Body`.** The generated
  Structure section is full of file and domain names; scored as prose, every doc
  would match its neighbours' names. New code that judges a doc's text wants
  `Prose()`; code that displays it wants `Body`.
- **The Structure section must render identically from any checkout.** It uses
  only the tree, never git churn or history, or shallow CI clones would disagree
  with the machine that ran refresh. Never feed it a `Lagging` index.
- **The body signal is the best SECTION's score, not the whole body's.**
  `scoreSectionMatch` takes the max over sections (heading path included).
  Whole-body scoring let a 70 KB doc win on query words scattered across forty
  sections. A blend with the whole-body score tied on the eval set but kept the
  big docs on top in a real corpus, so do not reintroduce one without checking a
  large-doc corpus too.
- **Excerpts use BM25 over passages, not the doc scorer.** The doc scorer's
  saturating TF picks repetitive tables; presence-only picks the longest bullet.
  Passage IDF is measured over the candidate passages, not docs.
- **Every output budget is bytes/4.** `bytesPerToken` in `excerpts.go`; show
  defaults to 8000 tokens because Claude Code rejects tool results over ~25K
  and Codex keeps only head+tail of output over ~10K.

- **Scoring is additive and clamped at 1.0.** Signals (tag 0.5/0.6, name
  0.4/0.5/0.6, path, body, `semanticWeight` 0.45) sum, then multiply by
  `kindWeight`, then clamp. The clamp means docs that saturate at 1.0 stop being
  distinguishable from each other — discrimination is worst exactly among the
  top results, where it matters most. Know this before "just tuning a weight".
- The constants are hand-tuned with no derivation. `eval_test.go` is the
  regression ratchet — run it before and after any scoring change; do not adjust
  a weight on intuition alone.
- `kindWeight` is what keeps a wiki page from outranking a curated domain doc
  that shares vocabulary. Adding a new `Kind` without adding it to `kindWeight`
  gives it full curated weight by default.
- Path matching only runs when the query looks like a path, so `related_paths`
  globs are dead weight for prose queries.
- The embedding cache (`.rivet/embeddings/`) is deterministic and **meant to be
  committed**; the recon cache (`.rivet/recon/`) is derived and gitignored. Don't
  conflate them.
- `CountActive` counts files *without* `promoted: true` — that is what the
  promotion nudge in [[mcp]] thresholds against.
- **Lint is corpus-wide, not per-doc.** `broken-wikilink` and `duplicate-name`
  need every name up front, so `Lint` builds the index and hands it to
  `lintDoc`. Passing nil skips link checking rather than reporting every link as
  broken — relevant if you ever lint a single doc in isolation.
- **`looksLikeFilePath` is deliberately conservative**, and the interesting part
  is why it *rejects* things. Backticks in prose hold flags, arity notation,
  module refs and MIME types; a false positive invents a "stale reference" for
  something that was never a path. A candidate qualifies via a conventional
  source prefix (which fires whether or not the dir exists — a reference into a
  missing lib directory *is* stale) or a first segment that's a real directory.
  Dot-directories are excluded: docs legitimately mention `.rivet/embeddings/`
  before anything creates it.
- **Intent markers are found by `git grep`, not recon.** Untracked files count,
  gitignored ones don't, and markdown never does — a README mentioning a rule
  documents it, it doesn't enforce it. Outside git it falls back to a walk.
  Rivet's own source must never contain a literal marker followed by an ID
  (tests build it as `"rivet:" + "intent"`), or its CI flags a reference to a
  rule rivet doesn't define. `testdata/` is excluded by default for the same reason.
- **A scan failure is an error, not an empty result.** `CheckIntentInTree`
  reports `intent-scan-failed` rather than "no markers", which would fail every
  invariant for the wrong reason — or, for a project with only policies, pass.
- **Supervised rule writing is gated by MCP elicitation, not by the library.**
  Anything linking package context can call `ApplyProposalPlan`; the only
  approval path is `rivet.intent-approve`, which asks the person through
  elicitation — a prompt the client shows the user, whose answer never
  passes through the model. There is deliberately no CLI approve (`rivet intent
  approve` is a hidden stub that refuses): anything a shell can run, an agent
  can run. Never add a `--yes` flag or a tool argument that approves. Clients
  that didn't advertise form elicitation, or negotiated a pre-2025-06-18 protocol,
  are refused rather than approved silently.
- **Codex specifics (verified with Codex 0.160.1, pinned in CI).** Codex
  refuses every MCP call not annotated `readOnlyHint` under `codex exec`, so
  tool annotations are derived from the safety label — a safe tool that writes
  must be listed in `statefulSafeTools`. Codex auto-ACCEPTS an elicitation
  whose schema has no properties when approvals are off with full disk access,
  and drops the question if a boolean property uses keys beyond type/title/
  description/default. So the form is one required `approve` boolean with no
  default, and accepting without `approve: true` approves nothing;
  `approvalSchema` and its test pin this. Codex reaches MCP tools from JS "code mode" as
  `mcp__rivet__<name with . and - as _>`.
- **The server can ask the client mid-call (before 2026-07-28; see [[mcp]]).** `conn.request` (`internal/mcp/client.go`)
  writes a server request and reads until its response arrives, answering pings
  inline and queueing other client messages for the main loop. Anything that
  reads stdin in `Serve` must go through `conn.next`, or queued messages are lost.
- Intent docs are named `intent/<file>` so they never collide with the domain
  doc they govern, and inherit its `related_paths` when they declare none.
- Lint exits non-zero on errors, or on anything with `--strict`. CI runs
  `--strict` against this repo's own docs, so a broken link fails the build.
