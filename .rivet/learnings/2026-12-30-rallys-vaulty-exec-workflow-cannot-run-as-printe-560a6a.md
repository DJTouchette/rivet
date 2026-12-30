---
title: Rally's vaulty exec workflow cannot run as printed
date: 2026-12-30
confidence: high
suggested_doc: tool-embedding
related_paths:
  - internal/rally/**
promoted: false
---

# Rally's vaulty exec workflow cannot run as printed

## Observation
Checked against rally adae675 and vaulty v0.4.0. Rally's README and every hint it prints say 'vaulty exec --secrets A,B -- rally sync', but the flag is --secret (repeatable), so it fails as unknown. With the right flag, vaulty exec runs the command in the daemon's working directory, not the caller's, because the CLI never sends work_dir. The daemon also does not see secrets set after it started. Separately, rally writes GitHub tickets to tickets/github-owner/repo#N.md, whose directory does not exist, so a GitHub sync fails on its first ticket.

## Impact
The documented Rally and Vaulty loop does not work end to end; rivet's side of the contract is fine.

## Recommendation
Fix in the rally and vaulty repos. If rally changes how it names GitHub ticket files, update readTicketFile in internal/rally/pins.go with it.
