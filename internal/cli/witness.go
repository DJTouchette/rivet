package cli

import (
	"github.com/djtouchette/rivet/internal/recon"
	"github.com/djtouchette/rivet/internal/witness"
	witnessapp "github.com/djtouchette/witness/pkg/embedded"
	"github.com/spf13/cobra"
)

func newWitnessCmd() *cobra.Command {
	cmd := witnessapp.NewCommand(witness.PinnedVersion)
	cmd.Use = "witness"
	cmd.Short = "Test selector — find which tests to run for changed files"
	// Witness builds on recon's index; point it at .rivet/recon/ like the MCP
	// adapter so it doesn't build its own .recon/ alongside.
	useRivetCacheDir(cmd)

	return cmd
}

// useRivetCacheDir repoints an embedded witness command tree at .rivet/recon/,
// matching what the MCP adapter (internal/witness) injects on every call.
//
// Without this the CLI falls back to witness's own default of <root>/.recon/,
// so it builds and maintains a second index that `rivet serve` never reads —
// duplicated scan cost plus two caches that answer the same question
// differently as they age apart.
//
// The flag is rewritten rather than hard-wired so an explicit `--cache-dir` on
// the command line still wins: pflag parses after this and overwrites the
// value. DefValue is updated too so `--help` doesn't advertise a default the
// command no longer uses.
//
// Both flag sets are checked at every level so it keeps working wherever the
// tool binds the flag; today witness declares it per subcommand.
func useRivetCacheDir(cmd *cobra.Command) {
	dir := recon.CacheDir()
	if f := cmd.PersistentFlags().Lookup("cache-dir"); f != nil {
		_ = f.Value.Set(dir)
		f.DefValue = dir
	}
	if f := cmd.Flags().Lookup("cache-dir"); f != nil {
		_ = f.Value.Set(dir)
		f.DefValue = dir
	}
	for _, sub := range cmd.Commands() {
		useRivetCacheDir(sub)
	}
}
