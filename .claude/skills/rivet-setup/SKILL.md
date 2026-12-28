---
name: rivet-setup
description: Initialize rivet, scaffold context docs, and fill them out from the code
---

Set up rivet for this project from scratch. This runs the full initialization pipeline.

## Steps

### 1. Initialize rivet

Run:
```
rivet init
```

This creates .rivet/ config, adds the MCP server to .mcp.json, and installs Claude Code skills.
If rivet is already initialized, skip this step.

### 2. Scaffold context docs

Run:
```
rivet context scaffold
```

This analyzes the codebase (structure, frameworks, high-churn files) and generates starter context documents in .rivet/context/ with placeholder sections.

If all docs already exist (scaffold reports 0 written), skip to step 3.

### 3. Fill out context docs

For each context document that has <!-- placeholder --> comments:

a. Read the document to see its domain name, tags, and related_paths.

b. Gather information:
   - `rivet.intent` with the path of its main files, for business rules already written down
   - Search for the domain name to find the relevant files and who calls them
   - Read the actual source files to understand the logic

c. Fill in the placeholder sections:
   - **Overview**: 2-4 sentences on what this domain does and its responsibilities
   - **Key modules**: List the important files with a one-line description of each
   - **Failure modes**: How does this domain fail? Error handling, retries, circuit breakers, silent failures
   - **Gotchas**: Non-obvious things — edge cases, implicit dependencies, ordering requirements, common mistakes

Writing guidelines:
- Write for an AI reader — focus on how things connect, not what is obvious from the code
- Keep each doc concise: 20-40 lines of content
- Preserve existing frontmatter and high-risk files sections
- Leave the Structure section between the `<!-- rivet:structure -->` markers alone; `rivet context refresh` generates it, so Key modules should explain rather than repeat it
- Don't exhaustively list every function; focus on what matters for someone making changes

### 4. Draft the business rules

Context docs describe the code; business rules say what it must keep doing. While reading, note the rules the code clearly depends on (limits, immutability, who may do what). Ask the user which are real requirements, draft each one they confirm with `rivet.intent-propose`, and call `rivet.intent-approve` so they can approve it. A rule inferred from code alone may be a bug, so never present it as decided.

### 5. Sync

Run:
```
rivet sync
```

This updates CLAUDE.md with the rivet capabilities and context document index.

$ARGUMENTS
