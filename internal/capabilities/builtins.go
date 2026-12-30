package capabilities

import "strings"

// BuiltinGroups selects which optional builtin groups a project gets.
// witness.* has no switch here on purpose: it needs no configuration and works
// in any git repo, so it is never gated.
type BuiltinGroups struct {
	Schema bool
	Vaulty bool
}

// BuiltinsFor returns Builtins() minus the optional groups this project isn't
// set up for. Every tool definition is spent context window in the MCP tool
// list before any work starts, so a repo with no database configured should not
// pay for twelve schema.* definitions whose every call would fail anyway.
func BuiltinsFor(g BuiltinGroups) []Capability {
	all := Builtins()
	out := make([]Capability, 0, len(all))
	for _, c := range all {
		if strings.HasPrefix(c.Name, "schema.") && !g.Schema {
			continue
		}
		if strings.HasPrefix(c.Name, "vaulty.") && !g.Vaulty {
			continue
		}
		out = append(out, c)
	}
	return out
}

// Builtins returns capabilities that are always available in rivet,
// regardless of project config. They run in-process via their embedded
// dependencies.
//
// There is no code search here: agents have their own, and rivet's job is what
// they cannot find by searching — the rules, the context, the tests to run.
func Builtins() []Capability {
	return []Capability{
		// --- Schema: database intelligence ---
		{
			Name:        "schema.overview",
			Kind:        KindTool,
			Description: "Summary of configured databases and migration status. No args needed.",
			Command:     []string{"schema", "overview"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "No arguments required",
		},
		{
			Name:        "schema.tables",
			Kind:        KindTool,
			Description: "List every table in the target database with row estimates and sizes. Use --db to pick a non-default connection. Args: [\"--db\", \"prod\"]",
			Command:     []string{"schema", "tables"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "Optional: [\"--db\", \"<name>\"] to target a non-default database",
		},
		{
			Name:        "schema.describe",
			Kind:        KindTool,
			Description: "Show columns, indexes, and foreign keys for a single table. Args: [\"users\"] or [\"public.orders\"]",
			Command:     []string{"schema", "describe"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "Table name (optionally schema-qualified). Example: [\"orders\"], [\"public.users\"]",
		},
		{
			Name:        "schema.indexes-unused",
			Kind:        KindTool,
			Description: "Indexes with zero reads (pure write cost) — drop candidates. Read from pg_stat_user_indexes (Postgres) or sys.dm_db_index_usage_stats (MSSQL).",
			Command:     []string{"schema", "indexes", "unused"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "No arguments required. Optional: [\"--db\", \"<name>\"]",
		},
		{
			Name:        "schema.indexes-redundant",
			Kind:        KindTool,
			Description: "Indexes whose columns are fully covered by another index on the same table — classic redundancy.",
			Command:     []string{"schema", "indexes", "redundant"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "No arguments required. Optional: [\"--db\", \"<name>\"]",
		},
		{
			Name:        "schema.indexes-missing",
			Kind:        KindTool,
			Description: "Indexes the engine + code analysis suggest adding. Combines MSSQL missing-index DMVs / pg_qualstats with WHERE/JOIN/ORDER BY columns extracted from Dapper, Go, Python, and Node source.",
			Command:     []string{"schema", "indexes", "missing"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "No arguments required. Optional: [\"--db\", \"<name>\"]",
		},
		{
			Name:        "schema.indexes-list",
			Kind:        KindTool,
			Description: "List every index in the target database with columns, uniqueness, and size.",
			Command:     []string{"schema", "indexes", "list"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "No arguments required. Optional: [\"--db\", \"<name>\"]",
		},
		{
			Name:        "schema.queries-extracted",
			Kind:        KindTool,
			Description: "SQL statements found in application source (Dapper/C#, Go database/sql and sqlx, Python psycopg/SQLAlchemy, Node pg/knex/prisma).",
			Command:     []string{"schema", "queries", "extracted"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "No arguments required",
		},
		{
			Name:        "schema.queries-slow",
			Kind:        KindTool,
			Description: "Top expensive queries from the engine log (pg_stat_statements / sys.dm_exec_query_stats).",
			Command:     []string{"schema", "queries", "slow"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "Optional: [\"--limit\", \"50\"] to change the cap",
		},
		{
			Name:        "schema.coverage",
			Kind:        KindTool,
			Description: "Per-table map of which application queries hit the table and whether their predicates are covered by an existing index.",
			Command:     []string{"schema", "coverage"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "No arguments required. Optional: [\"--db\", \"<name>\"]",
		},
		{
			Name:        "schema.migrations",
			Kind:        KindTool,
			Description: "Reconstruct a schema statically from SQL migration files — no DB connection needed.",
			Command:     []string{"schema", "migrations"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "No arguments required",
		},
		{
			Name:        "schema.refresh",
			Kind:        KindTool,
			Description: "Re-read catalog and stats from every configured database into the local snapshot cache.",
			Command:     []string{"schema", "refresh"},
			Output:      "text",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "No arguments required. Optional: [\"--db\", \"<name>\"] to refresh only one",
		},
		// --- Witness: test selector ---
		//
		// Witness fails closed: it would rather run too many tests, or exit
		// non-zero, than report a pass it did not earn. These descriptions are
		// the only place the agent learns that, so they must state the unhappy
		// paths — a caller that reads "no tests selected, exit 0" as "nothing to
		// test" turns witness's loudest signal into a false green.
		//
		// They must also be true of the witness rivet actually embeds, which is
		// a TAGGED module version (internal/witness.PinnedVersion), not the
		// sibling working tree. Two rules follow, and both are enforced by tests
		// in internal/witness:
		//
		//   - Name no flag the pinned build rejects. --fallback,
		//     --require-coverage and --signals are v0.5.0 flags; against v0.4.2
		//     each one exits 1 as unknown, so advertising them hands the agent a
		//     broken invocation.
		//   - Never phrase the fail-closed rule as a CONDITION on a summary
		//     field. "safe when summary.unmapped is empty" evaluates to "safe"
		//     on every run against a build that has no summary.unmapped — the
		//     advice inverts into the false green it was written to prevent. An
		//     empty selection is unproven by default; a summary field, when
		//     present, only says what specifically went unaccounted for.
		{
			Name:        "witness.select",
			Kind:        KindTool,
			Description: "Select tests to run based on changed files. Uses dependency graph, co-change history, and hotspot scoring. Returns JSON: tests[] plus a summary. AN EMPTY tests[] IS NOT A GREEN LIGHT — it means witness selected nothing, which is only the same as \"nothing needs testing\" when you have checked why. Treat it as unproven: run the project's full test suite, or say plainly that coverage could not be established. If summary carries unmapped (changed files no selected test covers), not_indexed (files witness could not see) or analysis_error, those name exactly what went unaccounted for; summary.truncated means the list was capped by --max. No args = use git diff. Args: [\"path/to/changed.ex\"] or [\"path/a.ex\", \"path/b.ex\"]. Useful flags: [\"--kind\", \"unit\"], [\"--exclude\", \"glob\"], [\"--max\", \"100\"], [\"--min-score\", \"0.3\"]. Other flags vary by embedded witness version — pass [\"--help\"] to see the ones this build accepts rather than guessing",
			Command:     []string{"witness", "select"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "Changed file paths, or no args to detect from git diff. Example: [\"lib/my_app/accounts.ex\"]. An empty tests[] is unproven, not safe: run the full suite or say coverage could not be established",
		},
		{
			Name: "witness.run",
			Kind: KindTool,
			Description: "Get the test-runner command(s) for the changed files, for you to execute yourself with your shell/Bash tool. This does NOT run the tests. " +
				"Output is ONE COMMAND PER LINE, not a single command: a polyglot repo can return several (e.g. line 1 'mix test test/shop/cart_test.exs', line 2 'npx jest --runTestsByPath assets/js/__tests__/cart.test.js'). " +
				"You MUST run EVERY line and report failure if ANY of them fails — running only the first line reports a pass for tests that never ran. " +
				"CHECK EACH LINE BEFORE RUNNING IT: the runner at the front has to match the files behind it. A single line handing .js files to 'mix test' is a known bug in older embedded witness builds; do not run it, fall back to witness.select and name the tests yourself. " +
				"Exit code 1 with an explanation on stderr and NO command means witness refuses to guess an invocation it cannot get right — typically a language it has no test runner for. Do not improvise a command in that case: use witness.select, pick the tests, and say out loud that the selection was not runnable. " +
				"Zero lines with exit code 0 is unproven, NOT proof that nothing needed testing — witness may simply have selected nothing. Newer builds print the project's WHOLE-SUITE command instead when they cannot prove the selection is complete, and say so on stderr; that is deliberate, run it. Older builds just print less. Either way, an empty or suspiciously narrow answer is a reason to run the full suite, not to report a pass. " +
				"No args = use git diff. Args: [\"path/to/changed.ex\"]",
			Command:  []string{"witness", "select", "--format", "exec"},
			Output:   "text",
			Safety:   SafetyLevelSafe,
			Builtin:  true,
			ArgsHint: "Changed file paths, or no args to detect from git diff. Example: [\"lib/my_app/accounts.ex\"]. The reply is one command per line — run them all and take the worst exit code; exit code 1 means witness produced no runnable command, read stderr",
		},
		{
			Name:        "witness.staged",
			Kind:        KindTool,
			Description: "Select tests for staged git changes (pre-commit). Uses git diff --staged to detect files, then scores tests by dependency graph, co-change, and hotspots. Returns the same JSON as witness.select, with the same caveat: an empty tests[] is unproven, not proof that the commit is safe — check summary.unmapped and summary.not_indexed when present, and run the full suite when the selection cannot be vouched for. No args needed. Useful flags: [\"--kind\", \"unit\"], [\"--max\", \"100\"]",
			Command:     []string{"witness", "select", "--staged"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			ArgsHint:    "No arguments required — uses git diff --staged automatically. An empty tests[] is unproven, not safe; check summary.unmapped / summary.not_indexed when the build reports them",
		},
		{
			Name:        "witness.since",
			Kind:        KindTool,
			Description: "Select tests for all changes since a git ref (branch point, tag, or commit). Useful for PR review — finds every test affected by the branch. Returns the same JSON as witness.select, with the same caveat: an empty tests[] is unproven, not proof that the branch is safe — check summary.unmapped and summary.not_indexed when present, and run the full suite when the selection cannot be vouched for. Args: [\"main\"] or [\"v1.2.0\"] or [\"abc123\"]",
			Command:     []string{"witness", "select"},
			Output:      "json",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
			Params: []Param{
				{Name: "ref", Type: "string", Required: true, Description: "Git ref to compare against (branch, tag, or commit SHA)", Flag: "--since"},
			},
		},
		// --- Vaulty: secrets proxy ---
		{
			Name:        "vaulty.list",
			Kind:        KindTool,
			Description: "List stored secrets (names and policies, never values)",
			Command:     []string{"vaulty", "list"},
			Output:      "text",
			Safety:      SafetyLevelSafe,
			Builtin:     true,
		},
		{
			Name:        "vaulty.set",
			Kind:        KindTool,
			Description: "Add or update a secret and its limits: NAME --value V, with --domains for the hosts it may be sent to and --commands for the programs that may use it. Limits you leave out stay as they are",
			Command:     []string{"vaulty", "set"},
			Output:      "text",
			Safety:      SafetyLevelGuarded,
			Builtin:     true,
		},
		{
			Name:        "vaulty.remove",
			Kind:        KindTool,
			Description: "Remove a secret from the vault",
			// Approval is the executor's gate on a dangerous capability. Vaulty's
			// own y/N prompt has no stdin here and would abort every time.
			Command: []string{"vaulty", "remove", "--yes"},
			Output:  "text",
			Safety:  SafetyLevelDangerous,
			Builtin: true,
		},
		{
			Name:        "vaulty.exec",
			Kind:        KindTool,
			Description: "Run a command with secrets in its environment and redacted from its output: --secret NAME (repeatable) -- program arg arg. $NAME in an argument becomes the value. A secret limited to certain commands runs without a shell, so no pipes, redirects or &&. Runs in rivet's working directory",
			Command:     []string{"vaulty", "exec"},
			Output:      "text",
			Safety:      SafetyLevelGuarded,
			Builtin:     true,
		},
		{
			Name:        "vaulty.proxy",
			Kind:        KindTool,
			Description: "Make an HTTP request with a secret added by Vaulty and redacted from the response: METHOD URL --secret NAME, with --header and --body as needed. The host has to be one the secret is allowed for",
			Command:     []string{"vaulty", "proxy"},
			Output:      "json",
			Safety:      SafetyLevelGuarded,
			Builtin:     true,
		},
		{
			Name:        "vaulty.export-env",
			Kind:        KindTool,
			Description: "Export secrets as environment variables, with values redacted",
			Command:     []string{"vaulty", "export-env"},
			Output:      "text",
			Safety:      SafetyLevelGuarded,
			Builtin:     true,
		},
	}
}
