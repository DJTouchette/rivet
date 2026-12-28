---
title: Manifest safety typos and requires_approval both fail open
date: 2026-12-28
suggested_doc: capabilities
promoted: false
---

# Manifest safety typos and requires_approval both fail open

## Observation
A missing or misspelled safety in .rivet/capabilities.yaml becomes safe with no warning (Manifest.ToCapabilities), a manifest that does not parse is ignored without one (LoadManifestOrNil), and requires_approval in config.yaml is parsed but nothing reads it.

## Impact
A destructive project command can be listed as safe and run with no approval.
