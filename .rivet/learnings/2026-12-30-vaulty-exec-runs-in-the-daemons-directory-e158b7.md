---
title: vaulty exec runs in the daemon's directory
date: 2026-12-30
confidence: high
suggested_doc: tool-embedding
promoted: false
---

# vaulty exec runs in the daemon's directory

## Observation
Fixed in vaulty after v0.4.0. Up to v0.4.0, 'vaulty exec' ran in the daemon's working directory and the daemon did not see secrets set after it started. Now it runs in the caller's directory and picks up 'vaulty set' at once. Hand edits of vaulty.toml still need 'vaulty reload'. The flag is --secret, repeatable; there is no --secrets.
