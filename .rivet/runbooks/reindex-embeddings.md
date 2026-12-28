---
title: Re-index embeddings after docs change
triggers:
  - stale embeddings
  - recommend missing new docs
  - re-index embeddings
  - semantic results out of date
  - added context docs but recommend ignores them
severity: low
owner: rivet
last_tested: 2026-12-28
---

# Re-index embeddings after docs change

Semantic recommend reads precomputed vectors from `.rivet/embeddings/`. It also covers
intent rules. New or edited docs are still matched while the embedder is
running, but each `rivet context recommend` run embeds them again until they are
indexed.

## Steps

1. Make sure the embedder env is set (see the "Enable semantic search" runbook
   if `rivet context recommend` warns that semantic is disabled).
2. Re-index — only new or changed chunks are embedded, so this is cheap:
   ```bash
   rivet context index
   ```
3. Commit the updated `.rivet/embeddings/`. It is deterministic, but one new
   chunk renumbers the entries after it, so expect a large `manifest.json` diff.

## Verification

```bash
rivet context index                # again: "0 new/changed chunks"
rivet doctor | grep semantic       # OK, cached vectors match your model
rivet context recommend "<a topic from a doc you just added>"
# the new doc should appear with a semantic-match signal
```

The signal alone doesn't prove the index was used, because missing vectors are
embedded on the fly. The first two commands do.

## Notes

- Switching embedding models invalidates the cache (it's keyed by model). Only
  `rivet doctor` reports the mismatch; re-index after switching.
- With no usable embedder, `rivet context index` exits 1 and writes nothing.
  `rivet context recommend` warns and falls back to lexical matching.
- Vectors for text that no longer exists are kept. To drop them, delete
  `.rivet/embeddings/` and index again.
