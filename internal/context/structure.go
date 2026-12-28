package context

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Structure tracking keeps each domain doc's picture of the code — where the
// domain lives, what its main files export, which domains it depends on — in a
// generated section, so the part of the doc that goes stale fastest is never
// maintained by hand. `rivet context refresh` writes the section, `context
// lint` fails when it no longer matches, and the rivet.map tool shows every
// domain at once. Everything outside the markers belongs to people.

const (
	structureBegin   = "<!-- rivet:structure -->"
	structureEnd     = "<!-- /rivet:structure -->"
	structureHeading = "## Structure"
)

// Caps that keep a section readable. They apply after a deterministic ranking,
// so the same code always renders the same section.
const (
	maxStructureDirs    = 20
	maxStructureSymbols = 6
	// A domain with few directories can afford to list more of each.
	maxFilesFewDirs  = 8
	maxFilesManyDirs = 4
	fewStructureDirs = 4
	maxMapDirs       = 6
	maxMapUncovered  = 30
	mapBudgetBytes   = DefaultShowBudget * bytesPerToken
	projectRoot      = "."
)

// CodeFile is one non-test source file as the code index sees it.
type CodeFile struct {
	Path    string   // slash-separated, relative to the project root
	Symbols []string // exported top-level symbols, in source order
	Imports []string // project files it imports
	// ImportsIncomplete is set when some of its imports could not be resolved,
	// so a missing dependency may be a gap in the index rather than a fact.
	ImportsIncomplete bool
}

// CodeIndex is every non-test source file in the project.
type CodeIndex struct {
	Files []CodeFile
	// Lagging is set when unchanged files may still have the imports they
	// resolved to before other files were added, moved or removed.
	Lagging bool
}

// CodeIndexer indexes the project — satisfied by internal/recon.CodeFiles.
// Defined here so package context stays free of the recon dependency.
type CodeIndexer func() (CodeIndex, error)

// SectionState is how a domain doc's structure section compares to the code.
type SectionState string

const (
	SectionCurrent SectionState = "current"
	SectionStale   SectionState = "stale"
	SectionMissing SectionState = "missing"
	SectionBroken  SectionState = "broken"
)

// Structure is the project's domains laid over its code.
type Structure struct {
	Domains   []*DomainStructure // sorted by name
	Uncovered []string           // topmost directories with code no domain or module doc covers
	Lagging   bool               // see CodeIndex.Lagging
}

// DomainStructure is one domain's part of the code.
type DomainStructure struct {
	Doc        *Document
	Dirs       []StructureDir
	DependsOn  []string // names of domains it imports from
	UsedBy     []string // names of domains that import from it
	Incomplete bool     // some imports could not be resolved
}

// StructureDir is one directory a domain owns files in.
type StructureDir struct {
	Path  string
	Files []CodeFile // sorted by path
}

// BuildStructure assigns every file to the domain that owns it and derives the
// dependencies between domains. docs may hold any kinds: domain docs own
// files; module docs only count as covering a directory.
func BuildStructure(docs []*Document, index CodeIndex) *Structure {
	files := index.Files
	var domains, covering []*Document
	for _, d := range docs {
		switch d.Kind {
		case KindDomain:
			domains = append(domains, d)
			covering = append(covering, d)
		case KindModule:
			covering = append(covering, d)
		}
	}
	sort.Slice(domains, func(i, j int) bool { return domains[i].Name < domains[j].Name })

	owner := make(map[string]string, len(files))
	importers := make(map[string]int)
	covered := make(map[string]bool)
	for _, f := range files {
		if d := owningDomain(domains, f.Path); d != nil {
			owner[f.Path] = d.Name
			covered[f.Path] = true
		} else if owningDomain(covering, f.Path) != nil {
			covered[f.Path] = true
		}
		for _, imp := range f.Imports {
			if path.Dir(imp) != path.Dir(f.Path) {
				importers[imp]++
			}
		}
	}

	byName := make(map[string]*DomainStructure, len(domains))
	st := &Structure{Lagging: index.Lagging}
	for _, d := range domains {
		ds := &DomainStructure{Doc: d}
		byName[d.Name] = ds
		st.Domains = append(st.Domains, ds)
	}

	dirs := make(map[string]map[string][]CodeFile)
	deps := make(map[string]map[string]bool)
	used := make(map[string]map[string]bool)
	link := func(m map[string]map[string]bool, from, to string) {
		if m[from] == nil {
			m[from] = make(map[string]bool)
		}
		m[from][to] = true
	}
	for _, f := range files {
		name, ok := owner[f.Path]
		if !ok {
			continue
		}
		if dirs[name] == nil {
			dirs[name] = make(map[string][]CodeFile)
		}
		dir := path.Dir(f.Path)
		dirs[name][dir] = append(dirs[name][dir], f)
		if f.ImportsIncomplete {
			byName[name].Incomplete = true
		}
		for _, imp := range f.Imports {
			if to, ok := owner[imp]; ok && to != name {
				link(deps, name, to)
				link(used, to, name)
			}
		}
	}
	for name, ds := range byName {
		for _, dir := range sortedNames(dirs[name]) {
			ds.Dirs = append(ds.Dirs, StructureDir{Path: dir, Files: rankFiles(dirs[name][dir], importers)})
		}
		ds.DependsOn = sortedNames(deps[name])
		ds.UsedBy = sortedNames(used[name])
	}

	if len(domains) > 0 {
		st.Uncovered = uncoveredDirs(files, covered)
	}
	return st
}

// owningDomain returns the doc whose related_paths claim a file most
// specifically, or nil. A pattern covering a directory beats one naming the
// single file: a doc that lists another domain's file is saying "related", and
// the directory it sits in says where it lives.
func owningDomain(docs []*Document, file string) *Document {
	var best *Document
	bestRank := 0
	for _, d := range docs {
		for _, p := range d.RelatedPaths {
			if r := claimRank(p, file); r > bestRank {
				best, bestRank = d, r
			}
		}
	}
	return best
}

// claimRank scores how specifically a pattern claims a file; 0 means it
// doesn't. Naming the file scores 1; covering its directory scores more the
// deeper the literal part of the pattern goes.
func claimRank(pattern, file string) int {
	pattern = strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(pattern), "./"), "/")
	if !strings.ContainsAny(pattern, "*?[") {
		switch {
		case pattern == file:
			return 1
		case strings.HasPrefix(file, pattern+"/"):
			return 2 + strings.Count(pattern, "/") + 1
		}
		return 0
	}
	if !governsPath(pattern, file) {
		return 0
	}
	literal := 0
	for _, seg := range strings.Split(pattern, "/") {
		if strings.ContainsAny(seg, "*?[") {
			break
		}
		literal++
	}
	return 2 + literal
}

// rankFiles puts the files that matter most first: used from other
// directories, then exporting more, then — in a package that exports nothing —
// pulling in more of the project, then by path.
func rankFiles(files []CodeFile, importers map[string]int) []CodeFile {
	out := append([]CodeFile(nil), files...)
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if x, y := importers[a.Path], importers[b.Path]; x != y {
			return x > y
		}
		if len(a.Symbols) != len(b.Symbols) {
			return len(a.Symbols) > len(b.Symbols)
		}
		if len(a.Imports) != len(b.Imports) {
			return len(a.Imports) > len(b.Imports)
		}
		return a.Path < b.Path
	})
	return out
}

// uncoveredDirs returns the topmost directories holding code of which no file,
// at any depth, is covered by a doc. The project root itself is skipped: loose
// files there are build and tool configuration more often than a domain.
func uncoveredDirs(files []CodeFile, covered map[string]bool) []string {
	hasCovered := make(map[string]bool) // dir → some file at or below it is covered
	for _, f := range files {
		if !covered[f.Path] {
			continue
		}
		for d := path.Dir(f.Path); !hasCovered[d]; d = path.Dir(d) {
			hasCovered[d] = true
			if d == projectRoot {
				break
			}
		}
	}
	found := make(map[string]bool)
	for _, f := range files {
		d := path.Dir(f.Path)
		if d == projectRoot || hasCovered[d] {
			continue
		}
		for {
			up := path.Dir(d)
			if up == projectRoot || hasCovered[up] {
				break
			}
			d = up
		}
		found[d] = true
	}
	return sortedNames(found)
}

func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Section renders the domain's structure section, markers included.
func (ds *DomainStructure) Section() string {
	var b strings.Builder
	b.WriteString(structureBegin + "\n" + structureHeading + "\n\n")
	b.WriteString("_Generated from the code by `rivet context refresh`. Edits here are overwritten._\n\n")

	if len(ds.Dirs) == 0 {
		b.WriteString("No source files belong to this domain: nothing in `related_paths` matches one, or another domain claims them more specifically.\n")
		b.WriteString(structureEnd)
		return b.String()
	}

	fmt.Fprintf(&b, "- **Depends on:** %s\n", nameList(ds.DependsOn))
	fmt.Fprintf(&b, "- **Used by:** %s\n", nameList(ds.UsedBy))
	if ds.Incomplete {
		b.WriteString("- Some imports here could not be resolved, so these lists may be incomplete.\n")
	}

	perDir := maxFilesFewDirs
	if len(ds.Dirs) > fewStructureDirs {
		perDir = maxFilesManyDirs
	}
	for i, d := range ds.Dirs {
		if i == maxStructureDirs {
			fmt.Fprintf(&b, "\nAnd %d more directories.\n", len(ds.Dirs)-i)
			break
		}
		fmt.Fprintf(&b, "\n`%s/`\n\n", d.Path)
		shown := d.Files
		if len(shown) > perDir {
			shown = shown[:perDir]
		}
		// Ranked to choose, by path to show: a file moving up the ranking
		// must not reorder the section.
		shown = append([]CodeFile(nil), shown...)
		sort.Slice(shown, func(i, j int) bool { return shown[i].Path < shown[j].Path })
		for _, f := range shown {
			fmt.Fprintf(&b, "- `%s`%s\n", path.Base(f.Path), symbolList(f.Symbols))
		}
		if more := len(d.Files) - len(shown); more > 0 {
			fmt.Fprintf(&b, "- and %d more\n", more)
		}
	}
	b.WriteString(structureEnd)
	return b.String()
}

func nameList(names []string) string {
	if len(names) == 0 {
		return "no other domain"
	}
	return strings.Join(names, ", ")
}

func symbolList(symbols []string) string {
	if len(symbols) == 0 {
		return ""
	}
	tail := ""
	if len(symbols) > maxStructureSymbols {
		symbols, tail = symbols[:maxStructureSymbols], ", …"
	}
	return ": `" + strings.Join(symbols, "`, `") + "`" + tail
}

// State compares the section in the doc with the code.
func (ds *DomainStructure) State() SectionState {
	lines := strings.Split(normalizeNewlines(ds.Doc.RawBody), "\n")
	begin, end, err := findStructure(lines)
	switch {
	case err != nil:
		return SectionBroken
	case begin < 0:
		return SectionMissing
	}
	have := make([]string, 0, end-begin+1)
	for _, l := range lines[begin : end+1] {
		have = append(have, strings.TrimRight(l, " \t"))
	}
	if strings.Join(have, "\n") != ds.Section() {
		return SectionStale
	}
	return SectionCurrent
}

// findStructure locates the marker lines, ignoring any inside fenced code.
// begin is -1 when there is no section. Markers that don't form exactly one
// pair are an error: guessing where the section ends could overwrite prose.
func findStructure(lines []string) (begin, end int, err error) {
	begin, end = -1, -1
	fence := ""
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:len(t)-len(strings.TrimLeft(t, t[:1]))]
			continue
		}
		switch t {
		case structureBegin:
			if begin >= 0 {
				return -1, -1, fmt.Errorf("more than one %s marker", structureBegin)
			}
			begin = i
		case structureEnd:
			if begin < 0 || end >= 0 {
				return -1, -1, fmt.Errorf("%s without a matching %s before it", structureEnd, structureBegin)
			}
			end = i
		}
	}
	if begin >= 0 && end < 0 {
		return -1, -1, fmt.Errorf("%s is never closed by %s", structureBegin, structureEnd)
	}
	return begin, end, nil
}

// spliceStructure replaces the section in a doc, or inserts it ahead of the
// first level-two heading. Nothing outside the markers changes, line endings
// included.
func spliceStructure(raw, section string) (string, error) {
	eol := "\n"
	if strings.Contains(raw, "\r\n") {
		eol = "\r\n"
	}
	// Split on "\n" alone so untouched lines keep whatever ending they had.
	lines := strings.Split(raw, "\n")
	sect := strings.Split(section, "\n")
	if eol == "\r\n" {
		for i := range sect {
			sect[i] += "\r"
		}
	}
	blank := strings.TrimSuffix(eol, "\n")

	begin, end, err := findStructure(lines)
	if err != nil {
		return "", err
	}
	if begin >= 0 {
		if !strings.HasSuffix(lines[end], "\r") {
			sect[len(sect)-1] = strings.TrimSuffix(sect[len(sect)-1], "\r")
		}
		out := append(append(append([]string(nil), lines[:begin]...), sect...), lines[end+1:]...)
		return strings.Join(out, "\n"), nil
	}

	at := firstSection(lines)
	if at < 0 {
		trimmed := strings.TrimRight(raw, "\r\n")
		return trimmed + eol + eol + strings.Join(sect, "\n") + "\n", nil
	}
	var out []string
	out = append(out, lines[:at]...)
	if at > 0 && strings.TrimSpace(lines[at-1]) != "" {
		out = append(out, blank)
	}
	out = append(out, sect...)
	out = append(out, blank)
	out = append(out, lines[at:]...)
	return strings.Join(out, "\n"), nil
}

// firstSection returns the line of the first "## " heading after any
// frontmatter and outside fenced code, or -1.
func firstSection(lines []string) int {
	i := 0
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	if i < len(lines) && strings.TrimSpace(lines[i]) == "---" {
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "---" {
				i = j + 1
				break
			}
		}
	}
	fenced := false
	for ; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(lines[i], "## ") {
			return i
		}
	}
	return -1
}

// Prose is the document body without its generated structure section. Scoring
// and prose lint read this: file and symbol names say where a domain lives,
// and counting them as its subject would drown what people wrote.
func (d *Document) Prose() string {
	if !strings.Contains(d.Body, structureBegin) {
		return d.Body
	}
	lines := strings.Split(d.Body, "\n")
	begin, end, err := findStructure(lines)
	if err != nil || begin < 0 {
		return d.Body
	}
	return strings.Join(append(append([]string(nil), lines[:begin]...), lines[end+1:]...), "\n")
}

// RefreshStructure rewrites the structure section of one domain doc on disk.
// It reports whether the file changed (or would, with dryRun).
func (ds *DomainStructure) RefreshStructure(dryRun bool) (bool, error) {
	if ds.State() == SectionCurrent {
		return false, nil
	}
	raw, err := os.ReadFile(ds.Doc.Path)
	if err != nil {
		return false, err
	}
	updated, err := spliceStructure(string(raw), ds.Section())
	if err != nil {
		return false, fmt.Errorf("%s: %w — fix the markers by hand, then refresh again", ds.Doc.Path, err)
	}
	if updated == string(raw) {
		return false, nil
	}
	if dryRun {
		return true, nil
	}
	return true, os.WriteFile(ds.Doc.Path, []byte(updated), 0644)
}

// TracksStructure reports whether any domain doc carries a structure section.
// The checks start then: a project that has never run refresh hasn't asked for
// them, and turning its CI red on upgrade would teach it to drop --strict.
func TracksStructure(docs []*Document) bool {
	for _, d := range docs {
		if d.Kind == KindDomain && strings.Contains(d.RawBody, structureBegin) {
			return true
		}
	}
	return false
}

// CheckStructure indexes the code and lints every domain doc's structure
// section against it. Not being able to look is itself an error: a doc nobody
// compared has not been shown to match.
func CheckStructure(docs []*Document, index CodeIndexer) []LintWarning {
	if !TracksStructure(docs) {
		return nil
	}
	code, err := index()
	if err != nil {
		return []LintWarning{{
			Document: "structure",
			Kind:     KindDomain,
			Severity: SeverityError,
			Rule:     "structure-unchecked",
			Message:  fmt.Sprintf("the code could not be indexed, so no structure section was checked: %v", err),
		}}
	}
	return LintStructure(BuildStructure(docs, code))
}

// LintStructure reports sections that no longer match the code and code that
// no doc covers.
func LintStructure(st *Structure) []LintWarning {
	var out []LintWarning
	for _, ds := range st.Domains {
		add := func(sev Severity, rule, msg string) {
			out = append(out, LintWarning{Document: ds.Doc.Name, Kind: ds.Doc.Kind, Path: ds.Doc.Path, Severity: sev, Rule: rule, Message: msg})
		}
		switch ds.State() {
		case SectionStale:
			add(SeverityError, "stale-structure", "the Structure section no longer matches the code — run 'rivet context refresh'")
		case SectionBroken:
			add(SeverityError, "broken-structure", fmt.Sprintf("the structure markers are not one %s … %s pair — fix them by hand", structureBegin, structureEnd))
		case SectionMissing:
			add(SeverityWarning, "missing-structure", "no Structure section — run 'rivet context refresh'")
		}
	}
	for _, dir := range st.Uncovered {
		out = append(out, LintWarning{
			Document: dir,
			Kind:     KindDomain,
			Path:     dir,
			Severity: SeverityWarning,
			Rule:     "uncovered-directory",
			Message:  "no domain or module doc covers this code — add it to a doc's related_paths, write a domain doc for it, or list it under context.structure_ignore in .rivet/config.yaml",
		})
	}
	return out
}

// Map renders the whole project: each domain, where it lives, and what it
// connects to.
func (st *Structure) Map() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Project map (%d domains)\n", len(st.Domains))
	stale := 0
	for i, ds := range st.Domains {
		var e strings.Builder
		fmt.Fprintf(&e, "\n## %s\n", ds.Doc.Name)
		if roots := rootDirs(ds.Dirs); len(roots) > 0 {
			fmt.Fprintf(&e, "Lives in: %s\n", strings.Join(roots, ", "))
			fmt.Fprintf(&e, "Depends on: %s\n", nameList(ds.DependsOn))
			fmt.Fprintf(&e, "Used by: %s\n", nameList(ds.UsedBy))
			if ds.Incomplete {
				e.WriteString("Some of its imports could not be resolved, so the connections may be incomplete.\n")
			}
		} else {
			e.WriteString("No source files belong to this domain.\n")
		}
		if b.Len()+e.Len() > mapBudgetBytes {
			fmt.Fprintf(&b, "\nNot shown, to stay within the output limit: %d more domains (%s first). List them with rivet.context-list.\n", len(st.Domains)-i, ds.Doc.Name)
			break
		}
		b.WriteString(e.String())
		if s := ds.State(); s == SectionStale || s == SectionBroken {
			stale++
		}
	}
	if len(st.Uncovered) > 0 {
		b.WriteString("\n## Not covered by any domain or module doc\n")
		for i, d := range st.Uncovered {
			if i == maxMapUncovered {
				fmt.Fprintf(&b, "- and %d more\n", len(st.Uncovered)-i)
				break
			}
			fmt.Fprintf(&b, "- %s/\n", d)
		}
	}
	if st.Lagging {
		b.WriteString("\nFiles changed since this large project was last fully indexed, so connections to or from new files may be missing. `rivet context refresh` indexes everything again.\n")
	} else if stale > 0 {
		fmt.Fprintf(&b, "\nThis map is read from the code now. The Structure section of %d domain doc(s) is out of date; `rivet context refresh` updates it.\n", stale)
	}
	b.WriteString("\nRead a domain's files, main symbols and gotchas with rivet.context-show.\n")
	return b.String()
}

// rootDirs collapses a domain's directories to the topmost ones, with the
// number of source files under each.
func rootDirs(dirs []StructureDir) []string {
	type root struct {
		path string
		n    int
	}
	var roots []root
	// dirs is sorted by path, but "a-b" sorts between "a" and "a/b", so every
	// root is checked rather than only the last.
	for _, d := range dirs {
		placed := false
		for i := range roots {
			if strings.HasPrefix(d.Path, roots[i].path+"/") {
				roots[i].n += len(d.Files)
				placed = true
				break
			}
		}
		if !placed {
			roots = append(roots, root{d.Path, len(d.Files)})
		}
	}
	var out []string
	for i, r := range roots {
		if i == maxMapDirs {
			out = append(out, fmt.Sprintf("and %d more directories", len(roots)-i))
			break
		}
		noun := "files"
		if r.n == 1 {
			noun = "file"
		}
		out = append(out, fmt.Sprintf("%s/ (%d %s)", r.path, r.n, noun))
	}
	return out
}
