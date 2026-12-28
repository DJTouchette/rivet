package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/djtouchette/rivet/internal/config"
	rivetctx "github.com/djtouchette/rivet/internal/context"
	"github.com/djtouchette/rivet/internal/recon"
	"github.com/spf13/cobra"
)

// codeIndex reads the project's code for structure tracking, honouring
// context.structure_ignore. quick trades exactness for speed on a large
// project; anything that writes or judges a doc must not set it.
func codeIndex(quick bool) rivetctx.CodeIndexer {
	return func() (rivetctx.CodeIndex, error) {
		cfg, err := config.LoadOrDefault("")
		if err != nil {
			return rivetctx.CodeIndex{}, err
		}
		return recon.CodeFiles(cfg.Context.StructureIgnore, quick)
	}
}

func loadStructure(quick bool) (*rivetctx.Structure, error) {
	docs, err := rivetctx.Load(".rivet/context")
	if err != nil {
		return nil, err
	}
	code, err := codeIndex(quick)()
	if err != nil {
		return nil, err
	}
	return rivetctx.BuildStructure(docs, code), nil
}

func newContextRefreshCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "refresh [domain...]",
		Short: "Rewrite each domain doc's Structure section from the code",
		Long: `Rewrite the generated Structure section of every domain doc, or only the ones
named: the domain's directories, main files and exported symbols, and which
domains it depends on or is used by.

Only the text between the <!-- rivet:structure --> markers changes. A doc
without the section gets one ahead of its first heading; everything people
wrote stays as it is. Review dates are left alone too: refreshing the
structure is not reviewing the doc.

A domain owns the files its related_paths cover. Where two docs cover a file,
the more specific directory pattern wins, and a pattern naming that one file
never takes it from the domain that covers its directory.

'rivet context lint' reports a section that no longer matches the code.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			return refreshStructure(args, dryRun)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show which docs would change without writing")
	return cmd
}

// refreshStructure refreshes the named domain docs, or all of them.
func refreshStructure(names []string, dryRun bool) error {
	st, err := loadStructure(false)
	if err != nil {
		return err
	}
	if len(st.Domains) == 0 {
		return errors.New("no domain docs in .rivet/context/domains — run 'rivet context scaffold' first")
	}

	targets := st.Domains
	if len(names) > 0 {
		byName := make(map[string]*rivetctx.DomainStructure, len(st.Domains))
		for _, ds := range st.Domains {
			byName[ds.Doc.Name] = ds
		}
		targets = nil
		for _, n := range names {
			ds := byName[strings.TrimSuffix(n, ".md")]
			if ds == nil {
				return fmt.Errorf("no domain doc named %q", n)
			}
			targets = append(targets, ds)
		}
	}

	// One doc with damaged markers must not stop the others.
	var errs []error
	changed := 0
	for _, ds := range targets {
		did, err := ds.RefreshStructure(dryRun)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if did {
			changed++
			fmt.Printf("  ~ %s\n", ds.Doc.Path)
		}
	}
	verb := "Refreshed"
	if dryRun {
		verb = "Dry run: would refresh"
	}
	fmt.Printf("%s the structure of %d of %d domain docs\n", verb, changed, len(targets))
	if len(names) == 0 {
		for _, dir := range st.Uncovered {
			fmt.Printf("  ! %s/ — no domain or module doc covers this code\n", dir)
		}
	}
	return errors.Join(errs...)
}

func newContextMapCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "map",
		Short: "Show the project's domains, where they live and how they connect",
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := loadStructure(true)
			if err != nil {
				return err
			}
			if len(st.Domains) == 0 {
				fmt.Println("No domain docs yet. 'rivet context scaffold' writes a starter doc per source directory.")
				return nil
			}
			fmt.Print(st.Map())
			return nil
		},
	}
}
