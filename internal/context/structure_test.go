package context

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func domainDoc(name string, paths ...string) *Document {
	return &Document{Name: name, Kind: KindDomain, RelatedPaths: paths}
}

func domainNamed(t *testing.T, st *Structure, name string) *DomainStructure {
	t.Helper()
	for _, d := range st.Domains {
		if d.Doc.Name == name {
			return d
		}
	}
	t.Fatalf("no domain %q", name)
	return nil
}

func ownedFiles(ds *DomainStructure) []string {
	var out []string
	for _, d := range ds.Dirs {
		for _, f := range d.Files {
			out = append(out, f.Path)
		}
	}
	return out
}

func TestBuildStructureOwnershipAndDependencies(t *testing.T) {
	files := []CodeFile{
		{Path: "src/orders/handler.ts", Imports: []string{"src/billing/invoice.ts", "src/orders/repo.ts"}},
		{Path: "src/orders/repo.ts"},
		{Path: "src/orders/tax/rate.ts", Imports: []string{"src/shared/x.ts"}},
		{Path: "src/billing/invoice.ts"},
		{Path: "src/billing-legacy/old.ts"},
		{Path: "src/shared/x.ts"},
	}
	st := BuildStructure([]*Document{
		// Names another domain's file as related, which must not take it.
		domainDoc("billing", "src/billing/**", "src/orders/handler.ts"),
		domainDoc("orders", "src/orders/**"),
		domainDoc("tax", "src/orders/tax/**"),
		{Name: "shared", Kind: KindModule, RelatedPaths: []string{"src/shared/**"}},
	}, CodeIndex{Files: files})

	for name, want := range map[string][]string{
		"billing": {"src/billing/invoice.ts"},
		"orders":  {"src/orders/handler.ts", "src/orders/repo.ts"},
		"tax":     {"src/orders/tax/rate.ts"},
	} {
		if got := ownedFiles(domainNamed(t, st, name)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s owns %v, want %v", name, got, want)
		}
	}
	if got := domainNamed(t, st, "orders").DependsOn; !reflect.DeepEqual(got, []string{"billing"}) {
		t.Errorf("orders depends on %v", got)
	}
	if got := domainNamed(t, st, "billing").UsedBy; !reflect.DeepEqual(got, []string{"orders"}) {
		t.Errorf("billing used by %v", got)
	}
	// A module doc covers src/shared; the similarly named directory is not covered.
	if want := []string{"src/billing-legacy"}; !reflect.DeepEqual(st.Uncovered, want) {
		t.Errorf("uncovered = %v, want %v", st.Uncovered, want)
	}
}

func TestClaimRank(t *testing.T) {
	for _, tt := range []struct {
		pattern, file string
		claims        bool
	}{
		{"src/orders/**", "src/orders/a.ts", true},
		{"src/orders", "src/orders/deep/a.ts", true},
		{"src/orders/", "src/orders/a.ts", true},
		{"./src/orders/*", "src/orders/deep/a.ts", true},
		{"src/orders", "src/orders-old/a.ts", false},
		{"src/**/orders/**", "src/v2/orders/a.ts", true},
		{"src/orders/a.ts", "src/orders/b.ts", false},
	} {
		if got := claimRank(tt.pattern, tt.file) > 0; got != tt.claims {
			t.Errorf("claimRank(%q, %q) claims = %v, want %v", tt.pattern, tt.file, got, tt.claims)
		}
	}
}

func TestUncoveredCollapsesToTopmostDirectory(t *testing.T) {
	st := BuildStructure([]*Document{domainDoc("a", "src/a/**")}, CodeIndex{Files: []CodeFile{
		{Path: "main.go"}, {Path: "src/boot.go"}, {Path: "src/a/x.go"},
		{Path: "src/b/x.go"}, {Path: "src/b/deep/y.go"}, {Path: "tools/one/z.go"}, {Path: "tools/two/z.go"},
	}})
	if want := []string{"src/b", "tools"}; !reflect.DeepEqual(st.Uncovered, want) {
		t.Errorf("uncovered = %v, want %v", st.Uncovered, want)
	}
	if st := BuildStructure(nil, CodeIndex{Files: []CodeFile{{Path: "src/x.go"}}}); len(st.Uncovered) != 0 {
		t.Errorf("a project with no domain docs reported %v", st.Uncovered)
	}
}

func TestSpliceStructure(t *testing.T) {
	const sect = structureBegin + "\nnew\n" + structureEnd
	for name, tt := range map[string]struct{ in, want string }{
		"inserts before first heading": {
			"---\n## not a heading\ntags: [a]\n---\n\n# T\n\nIntro.\n\n## Overview\n\nMine.\n",
			"---\n## not a heading\ntags: [a]\n---\n\n# T\n\nIntro.\n\n" + sect + "\n\n## Overview\n\nMine.\n"},
		"skips headings in code": {
			"# T\n\n```md\n## x\n```\n\n## Real\n", "# T\n\n```md\n## x\n```\n\n" + sect + "\n\n## Real\n"},
		"appends without a heading": {"# T\n\nIntro.", "# T\n\nIntro.\n\n" + sect + "\n"},
		"replaces in place": {
			"# T\n\n## A\n\nkeep\n" + structureBegin + "\nold\nold\n" + structureEnd + "\n## B\nkeep  \n",
			"# T\n\n## A\n\nkeep\n" + sect + "\n## B\nkeep  \n"},
		"keeps CRLF": {
			"# T\r\n\r\n## A\r\nx\r\n",
			"# T\r\n\r\n" + strings.ReplaceAll(sect, "\n", "\r\n") + "\r\n\r\n## A\r\nx\r\n"},
		"ignores a fenced example": {
			"# T\n\n```md\n" + structureBegin + "\n```\n", "# T\n\n```md\n" + structureBegin + "\n```\n\n" + sect + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := spliceStructure(tt.in, sect)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tt.want)
			}
			if again, err := spliceStructure(got, sect); err != nil || again != got {
				t.Errorf("not idempotent (%v):\n%q", err, again)
			}
		})
	}
}

// A damaged pair of markers must never be guessed at: the text after a lost
// end marker is somebody's prose.
func TestBrokenMarkersAreRefused(t *testing.T) {
	for name, body := range map[string]string{
		"never closed": "# T\n" + structureBegin + "\nx\n## Mine\nprose\n",
		"end first":    "# T\n" + structureEnd + "\n" + structureBegin + "\n",
		"two begins":   "# T\n" + structureBegin + "\n" + structureBegin + "\n" + structureEnd + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "a.md")
			writeFile(t, p, body)
			ds := &DomainStructure{Doc: &Document{Name: "a", Kind: KindDomain, RawBody: body, Path: p}}
			if ds.State() != SectionBroken {
				t.Errorf("state = %s", ds.State())
			}
			if _, err := ds.RefreshStructure(false); err == nil {
				t.Error("refresh did not refuse")
			}
			if got, _ := os.ReadFile(p); string(got) != body {
				t.Errorf("file was changed:\n%s", got)
			}
			ws := LintStructure(&Structure{Domains: []*DomainStructure{ds}})
			if len(ws) != 1 || ws[0].Rule != "broken-structure" || ws[0].Severity != SeverityError {
				t.Errorf("lint = %+v", ws)
			}
		})
	}
}

func TestCheckStructure(t *testing.T) {
	index := func(files ...CodeFile) CodeIndexer {
		return func() (CodeIndex, error) { return CodeIndex{Files: files}, nil }
	}
	rules := func(ws []LintWarning) (out []string) {
		for _, w := range ws {
			out = append(out, w.Rule)
		}
		return out
	}
	doc := domainDoc("a", "src/a/**")
	doc.RawBody = "# A\n"
	code := CodeFile{Path: "src/a/x.go", Symbols: []string{"X"}}

	// Nobody has run refresh: the project hasn't opted in, whatever the code says.
	failing := func() (CodeIndex, error) { return CodeIndex{}, errors.New("boom") }
	if ws := CheckStructure([]*Document{doc}, failing); ws != nil {
		t.Errorf("untracked project got %v", rules(ws))
	}

	section := BuildStructure([]*Document{doc}, CodeIndex{Files: []CodeFile{code}}).Domains[0].Section()
	doc.RawBody = "# A\n\n" + section + "\n"
	if ws := CheckStructure([]*Document{doc}, index(code)); ws != nil {
		t.Errorf("current section got %v", rules(ws))
	}
	crlf := *doc
	crlf.RawBody = strings.ReplaceAll(doc.RawBody, "\n", "\r\n")
	if ws := CheckStructure([]*Document{&crlf}, index(code)); ws != nil {
		t.Errorf("CRLF checkout got %v", rules(ws))
	}

	other := domainDoc("b", "src/b/**")
	ws := CheckStructure([]*Document{doc, other}, index(code, CodeFile{Path: "src/a/new.go"}, CodeFile{Path: "src/c/x.go"}))
	if want := []string{"stale-structure", "missing-structure", "uncovered-directory"}; !reflect.DeepEqual(rules(ws), want) {
		t.Errorf("rules = %v, want %v", rules(ws), want)
	}

	// Code that couldn't be read is an error, never a pass.
	ws = CheckStructure([]*Document{doc}, failing)
	if len(ws) != 1 || ws[0].Rule != "structure-unchecked" || ws[0].Severity != SeverityError {
		t.Errorf("failed index got %+v", ws)
	}
}

func TestSectionCaps(t *testing.T) {
	var files []CodeFile
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "z"} {
		files = append(files, CodeFile{Path: "src/a/" + n + ".go", Symbols: []string{"X"}})
	}
	files[8].Symbols = []string{"One", "Two", "Three", "Four", "Five", "Six", "Seven"}
	files = append(files, CodeFile{Path: "src/b/u.go", Imports: []string{"src/a/h.go"}, ImportsIncomplete: true})
	got := BuildStructure([]*Document{domainDoc("a", "src/**")}, CodeIndex{Files: files}).Domains[0].Section()
	for _, want := range []string{
		"- `z.go`: `One`, `Two`, `Three`, `Four`, `Five`, `Six`, …\n", // most exports survives the cap
		"- `h.go`: `X`\n",                   // so does the one used elsewhere
		"- and 1 more\n",                    //
		"could not be resolved",             //
		"**Depends on:** no other domain\n", //
	} {
		if !strings.Contains(got, want) {
			t.Errorf("section lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "`g.go`") {
		t.Errorf("lowest-ranked file should be cut:\n%s", got)
	}
}

func TestProseLeavesOutStructure(t *testing.T) {
	d := &Document{Name: "a", Title: "A", Body: "# A\n\nMine.\n\n" + structureBegin + "\n## Structure\n`zebra.go`\n" + structureEnd + "\n\n## Notes\n\nAlso mine.\n"}
	for _, text := range []string{d.Prose(), d.EmbeddingText()} {
		if strings.Contains(text, "zebra") || !strings.Contains(text, "Mine.") || !strings.Contains(text, "Also mine.") {
			t.Errorf("got:\n%s", text)
		}
	}
	empty := &Document{Name: "a", Kind: KindDomain, Body: "# A\n\n" + structureBegin + "\n## Structure\n\ntext\n" + structureEnd + "\n"}
	var rules []string
	for _, w := range lintDoc(empty, t.TempDir(), nil) {
		rules = append(rules, w.Rule)
	}
	if !strings.Contains(strings.Join(rules, " "), "empty-body") {
		t.Errorf("a doc holding only the generated section is still empty; got %v", rules)
	}
}

func TestMapStaysWithinBudget(t *testing.T) {
	st := &Structure{}
	for i := 0; i < 2000; i++ {
		st.Domains = append(st.Domains, &DomainStructure{Doc: domainDoc("domain-with-a-long-name")})
	}
	got := st.Map()
	if len(got) > mapBudgetBytes+1000 {
		t.Errorf("map is %d bytes", len(got))
	}
	if !strings.Contains(got, "more domains") {
		t.Error("cut without saying so")
	}
}
