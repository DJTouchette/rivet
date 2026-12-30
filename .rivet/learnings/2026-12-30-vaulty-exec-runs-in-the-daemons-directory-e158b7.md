---
title: vaulty exec runs in the daemon's directory
date: 2026-12-30
confidence: high
suggested_doc: tool-embedding
promoted: false
---

# vaulty exec runs in the daemon's directory

## Observation
Checked against vaulty v0.4.0. 'vaulty exec' runs its command in the daemon's working directory, not the caller's, because the CLI never sends work_dir. The daemon also does not see secrets set after it started, so restart it after 'vaulty set'. The flag is --secret, repeatable; there is no --secrets.
