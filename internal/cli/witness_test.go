package cli

import (
	"strings"
	"testing"

	"github.com/djtouchette/rivet/internal/recon"
	"github.com/spf13/cobra"
)

// collectCacheDirs walks a command tree and records the current value of every
// "cache-dir" flag it finds, keyed by command path.
func collectCacheDirs(cmd *cobra.Command, prefix string, out map[string]string) {
	path := strings.TrimSpace(prefix + " " + cmd.Name())
	if f := cmd.PersistentFlags().Lookup("cache-dir"); f != nil {
		out[path] = f.Value.String()
	}
	if f := cmd.Flags().Lookup("cache-dir"); f != nil {
		out[path] = f.Value.String()
	}
	for _, sub := range cmd.Commands() {
		collectCacheDirs(sub, path, out)
	}
}

// The `rivet witness` CLI must read and write the same index as the MCP adapter
// in internal/witness, which injects --cache-dir .rivet/recon. Left alone, the
// embedded command defaults to <root>/.recon/ and builds a second, divergent
// index that `rivet serve` never reads.
func TestWitnessCLIUsesRivetCacheDir(t *testing.T) {
	want := recon.CacheDir()
	found := map[string]string{}
	collectCacheDirs(newWitnessCmd(), "", found)

	// A zero count means the upstream tool renamed or dropped the flag, which
	// would silently disable the injection — that's a failure, not a pass.
	if len(found) == 0 {
		t.Fatal("no cache-dir flag found in the witness command tree")
	}
	for path, got := range found {
		if got != want {
			t.Errorf("%s: cache-dir = %q, want %q", path, got, want)
		}
	}
}

// The default is rewritten, not hard-wired: a human debugging a stale index must
// still be able to point the command somewhere else. pflag parses after
// construction, so an explicit flag overwrites the injected value.
func TestCacheDirOverrideStillWins(t *testing.T) {
	const custom = "/tmp/rivet-test-cache"

	tests := []struct {
		name string
		// flags returns the flag set that carries cache-dir for this tool.
		flags func() *cobra.Command
		args  []string
	}{
		{
			name:  "witness select subcommand flag",
			flags: newWitnessCmd,
			args:  []string{"select", "--cache-dir", custom},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := tt.flags()

			target, remaining, err := root.Find(tt.args)
			if err != nil {
				t.Fatalf("find subcommand: %v", err)
			}
			// ParseFlags merges the persistent flags of the command chain, which
			// is exactly what cobra does at execution time.
			if err := target.ParseFlags(remaining); err != nil {
				t.Fatalf("parse flags: %v", err)
			}

			f := target.Flags().Lookup("cache-dir")
			if f == nil {
				t.Fatal("cache-dir flag not found after parsing")
			}
			if got := f.Value.String(); got != custom {
				t.Errorf("cache-dir = %q, want the user-supplied %q", got, custom)
			}
		})
	}
}
