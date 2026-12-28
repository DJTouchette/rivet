package recon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"

	reconlib "github.com/djtouchette/recon/pkg/recon"
	rivetctx "github.com/djtouchette/rivet/internal/context"
)

// codeLangs are the languages structure tracking follows, by extension, named
// as recon names them. Shell, SQL, markup and configuration are left out: they
// have no exported symbols or resolvable imports to track.
var codeLangs = map[string]string{
	".go": "go",
	".js": "javascript", ".jsx": "javascript", ".mjs": "javascript", ".cjs": "javascript",
	".ts": "typescript", ".tsx": "typescript", ".mts": "typescript",
	".py": "python", ".rs": "rust", ".rb": "ruby", ".ex": "elixir", ".erl": "erlang",
	".cs": "csharp", ".cshtml": "razor", ".razor": "razor", ".fs": "fsharp",
	".java": "java", ".kt": "kotlin", ".scala": "scala", ".clj": "clojure",
	".swift": "swift", ".c": "c", ".h": "c", ".cpp": "cpp", ".cc": "cpp", ".cxx": "cpp", ".hpp": "cpp",
	".php": "php", ".lua": "lua", ".dart": "dart", ".jl": "julia", ".zig": "zig",
	".vue": "vue", ".svelte": "svelte", ".astro": "astro",
}

// skippedDirs hold code that is vendored, generated, or only there for tests.
// The first two groups follow recon, which doesn't index them either.
var skippedDirs = map[string]bool{
	"vendor": true, "node_modules": true, "third_party": true, "external": true, "deps": true,
	"generated": true, "gen": true, "__generated__": true, "auto-generated": true,
	"testdata": true, "test": true, "tests": true, "spec": true,
	"__tests__": true, "__mocks__": true, "fixtures": true, "__fixtures__": true,
}

var generatedSuffixes = []string{
	".pb.go", ".pb.ts", ".generated.cs", ".designer.cs", ".g.cs", ".g.dart", ".min.js", ".d.ts",
}

// quickAbove is how many source files a project needs before a caller that
// asked for speed gets the incremental index instead of a full one. A full
// index runs at roughly 250 files a second.
const quickAbove = 2000

// CodeFiles returns every non-test source file under the working directory,
// with its exported symbols and the project files it imports, sorted by path.
// ignore holds globs to leave out.
//
// It uses recon's library rather than its CLI, because only the library exposes
// the import graph, and it indexes from scratch rather than through the shared
// cache. The shared cache is refreshed incrementally: recon rescans the
// imports of changed files only, but what an import resolves to also depends
// on which other files exist and what they declare. Add a file and its
// unchanged importers keep their old edges, so a warm cache and a fresh CI
// checkout would disagree about the same commit. The result is kept until any
// file changes, so only the first call after an edit pays for it.
//
// With quick set, a large project whose files changed since the last full index
// is answered from the shared cache, and the result is marked as lagging.
func CodeFiles(ignore []string, quick bool) (rivetctx.CodeIndex, error) {
	var none rivetctx.CodeIndex
	paths, err := listFiles()
	if err != nil {
		return none, fmt.Errorf("listing source files: %w", err)
	}
	key := treeKey(paths)
	if files, ok := loadCodeFiles(key); ok {
		return rivetctx.CodeIndex{Files: without(files, ignore)}, nil
	}

	var tracked []string
	for _, p := range paths {
		if _, ok := trackedLang(p); ok {
			tracked = append(tracked, p)
		}
	}
	if quick && len(tracked) > quickAbove {
		files, err := indexCode(tracked, CacheDir())
		if err != nil {
			return none, err
		}
		return rivetctx.CodeIndex{Files: without(files, ignore), Lagging: true}, nil
	}

	tmp, err := os.MkdirTemp("", "rivet-index-")
	if err != nil {
		return none, err
	}
	defer os.RemoveAll(tmp)
	files, err := indexCode(tracked, tmp)
	if err != nil {
		return none, err
	}
	saveCodeFiles(key, files)
	return rivetctx.CodeIndex{Files: without(files, ignore)}, nil
}

func without(files []rivetctx.CodeFile, ignore []string) []rivetctx.CodeFile {
	if len(ignore) == 0 {
		return files
	}
	var out []rivetctx.CodeFile
	for _, f := range files {
		if !rivetctx.MatchesAny(ignore, f.Path) {
			out = append(out, f)
		}
	}
	return out
}

// indexCode reads the given files' symbols and imports through a recon index
// kept in cacheDir.
func indexCode(paths []string, cacheDir string) ([]rivetctx.CodeFile, error) {
	r, err := reconlib.New(".", reconlib.WithCacheDir(cacheDir))
	if r != nil {
		defer r.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("indexing the code: %w", err)
	}

	symbols, err := r.Symbols("", -1)
	if err != nil {
		return nil, fmt.Errorf("reading symbols: %w", err)
	}
	byFile := make(map[string][]reconlib.SymbolInfo)
	for _, s := range symbols {
		byFile[s.File] = append(byFile[s.File], s)
	}
	resolvable := make(map[string]bool)
	for _, c := range r.ImportCoverage() {
		resolvable[c.Lang] = true
	}

	var out []rivetctx.CodeFile
	for _, p := range paths {
		if r.IsTestFile(p) {
			continue
		}
		// recon's own ignore rules (.reconignore) apply too.
		if fc, err := r.Context(p); err != nil || fc.Status != reconlib.StatusIndexed {
			continue
		}
		lang, _ := trackedLang(p)
		f := rivetctx.CodeFile{Path: p, Imports: r.ImportsOf(p)}
		if f.Symbols, err = exportedSymbols(p, lang, byFile[p]); err != nil {
			return nil, err
		}
		// A language recon has no import record for at all is one it may not
		// resolve; silence there must not read as "depends on nothing".
		stats := r.ImportStatsFor(p)
		f.ImportsIncomplete = !resolvable[lang] || (stats != nil && stats.Unresolved > 0)
		out = append(out, f)
	}
	return out, nil
}

// codeFilesFormat changes whenever this file or a new recon would derive
// something different from the same tree, so an upgrade never reuses an answer
// the old build gave.
const codeFilesFormat = "1"

type savedCodeFiles struct {
	Key   string              `json:"key"`
	Files []rivetctx.CodeFile `json:"files"`
}

func codeFilesPath() string { return filepath.Join(CacheDir(), "codefiles.json") }

// treeKey fingerprints everything the index depends on. Manifests decide how
// imports resolve, so every file counts except prose and rivet's own docs.
func treeKey(paths []string) string {
	h := sha256.New()
	fmt.Fprintln(h, codeFilesFormat, reconVersion())
	for _, p := range paths {
		if strings.HasPrefix(p, ".rivet/") || strings.HasSuffix(p, ".md") {
			continue
		}
		if info, err := os.Stat(p); err == nil {
			fmt.Fprintf(h, "%q %d %d\n", p, info.Size(), info.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func reconVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, d := range bi.Deps {
			if d.Path == "github.com/djtouchette/recon" {
				return d.Version
			}
		}
	}
	return ""
}

func loadCodeFiles(key string) ([]rivetctx.CodeFile, bool) {
	data, err := os.ReadFile(codeFilesPath())
	if err != nil {
		return nil, false
	}
	var saved savedCodeFiles
	if json.Unmarshal(data, &saved) != nil || saved.Key != key {
		return nil, false
	}
	return saved.Files, true
}

// saveCodeFiles is best effort: without it the next call indexes again. The
// rename keeps a concurrent reader from seeing half a file.
func saveCodeFiles(key string, files []rivetctx.CodeFile) {
	data, err := json.Marshal(savedCodeFiles{Key: key, Files: files})
	if err != nil || os.MkdirAll(CacheDir(), 0o755) != nil {
		return
	}
	tmp, err := os.CreateTemp(CacheDir(), "codefiles-*.tmp")
	if err != nil {
		return
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), codeFilesPath()) != nil {
		os.Remove(tmp.Name())
	}
}

// trackedLang returns the language of a file structure tracking follows.
func trackedLang(p string) (string, bool) {
	lang, ok := codeLangs[strings.ToLower(path.Ext(p))]
	if !ok {
		return "", false
	}
	name := strings.ToLower(path.Base(p))
	for _, s := range generatedSuffixes {
		if strings.HasSuffix(name, s) {
			return "", false
		}
	}
	// vite.config.ts, tailwind.config.js, …
	if strings.HasSuffix(strings.TrimSuffix(name, path.Ext(name)), ".config") {
		return "", false
	}
	for _, seg := range strings.Split(path.Dir(p), "/") {
		seg = strings.ToLower(seg)
		if skippedDirs[seg] || (len(seg) > 1 && seg[0] == '.') ||
			strings.HasSuffix(seg, ".tests") || strings.HasSuffix(seg, ".test") {
			return "", false
		}
	}
	return lang, true
}

// listFiles lists project files as slash-separated paths relative to the
// working directory: what git tracks or would add, or, outside a git
// repository, everything on disk.
func listFiles() ([]string, error) {
	var paths []string
	if exec.Command("git", "rev-parse", "--is-inside-work-tree").Run() == nil {
		out, err := exec.Command("git", "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
		if err != nil {
			return nil, fmt.Errorf("git ls-files: %w", err)
		}
		for _, p := range strings.Split(string(out), "\x00") {
			if p == "" {
				continue
			}
			// Tracked but deleted in the working tree.
			if _, err := os.Stat(p); err == nil {
				paths = append(paths, p)
			}
		}
	} else {
		err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if n := d.Name(); n != "." && (n[0] == '.' || skippedDirs[n]) {
					return fs.SkipDir
				}
				return nil
			}
			paths = append(paths, filepath.ToSlash(p))
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	// ls-files repeats a path that is mid-merge.
	sort.Strings(paths)
	uniq := paths[:0]
	for i, p := range paths {
		if i == 0 || p != paths[i-1] {
			uniq = append(uniq, p)
		}
	}
	return uniq, nil
}

// memberKinds are declarations inside a type. The type is what other code
// names first, so listing its members would only crowd it out.
var memberKinds = map[string]bool{"method": true, "property": true, "field": true, "constructor": true}

// valueKinds are listed only for a file that exports nothing else.
var valueKinds = map[string]bool{"constant": true, "const": true, "var": true, "variable": true}

// exportedSymbols returns the names a file offers to the rest of the project,
// in source order.
func exportedSymbols(file, lang string, syms []reconlib.SymbolInfo) ([]string, error) {
	if len(syms) == 0 {
		return nil, nil
	}
	exported := func(s reconlib.SymbolInfo) bool { return isExported(lang, s) }
	switch lang {
	case "javascript", "typescript":
		// `export` is not part of the signature recon reports.
		src, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		names := jsExports(string(src))
		exported = func(s reconlib.SymbolInfo) bool { return names[s.Name] }
	}

	sorted := append([]reconlib.SymbolInfo(nil), syms...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Line < sorted[j].Line })
	seen := make(map[string]bool)
	var main, values []string
	for _, s := range sorted {
		if memberKinds[s.Kind] || seen[s.Name] || !exported(s) {
			continue
		}
		seen[s.Name] = true
		if valueKinds[s.Kind] {
			values = append(values, s.Name)
		} else {
			main = append(main, s.Name)
		}
	}
	if len(main) == 0 {
		return values, nil
	}
	return main, nil
}

var (
	privateWord = regexp.MustCompile(`\b(private|internal|fileprivate|protected)\b`)
	publicWord  = regexp.MustCompile(`\bpublic\b`)
)

// isExported applies each language's visibility rule to a declaration.
func isExported(lang string, s reconlib.SymbolInfo) bool {
	sig := strings.TrimSpace(s.Signature)
	switch lang {
	case "go":
		return s.Name != "" && strings.ToUpper(s.Name[:1]) == s.Name[:1] && s.Name[0] != '_'
	case "rust":
		return strings.HasPrefix(sig, "pub ") || strings.HasPrefix(sig, "pub(")
	case "zig":
		return strings.HasPrefix(sig, "pub ")
	case "csharp", "java":
		return publicWord.MatchString(declaration(sig))
	case "elixir":
		return !strings.HasPrefix(sig, "defp") && !strings.HasPrefix(sig, "defmacrop")
	case "c", "cpp":
		return !strings.HasPrefix(sig, "static ")
	}
	return !strings.HasPrefix(s.Name, "_") && !privateWord.MatchString(declaration(sig))
}

// declaration is a signature up to its parameters or body, so a word inside
// those is not mistaken for a modifier.
func declaration(sig string) string {
	if i := strings.IndexAny(sig, "({="); i >= 0 {
		return sig[:i]
	}
	return sig
}

var (
	jsExportDecl    = regexp.MustCompile(`(?m)^\s*(?:@\w+(?:\([^\n]*\))?\s+)?export\s+(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?(?:async\s+)?(?:function\s*\*?|class|interface|type|const\s+enum|enum|const|let|var|namespace)\s+([\w$]+)`)
	jsExportDefault = regexp.MustCompile(`(?m)^\s*export\s+default\s+(?:[\w$.]+\()*([\w$]+)`)
	jsExportList    = regexp.MustCompile(`(?m)^\s*(?:export\s*(?:type\s*)?|module\.exports\s*=\s*)\{([^}]*)\}`)
	jsExportsProp   = regexp.MustCompile(`(?m)^\s*(?:module\.)?exports(?:\.[\w$]+)?\s*=\s*([\w$]+)`)
)

// jsExports finds the local names a JavaScript or TypeScript module exports.
func jsExports(src string) map[string]bool {
	names := make(map[string]bool)
	for _, re := range []*regexp.Regexp{jsExportDecl, jsExportDefault, jsExportsProp} {
		for _, m := range re.FindAllStringSubmatch(src, -1) {
			names[m[1]] = true
		}
	}
	// `export default function X` is a declaration; the default pattern sees
	// its keyword.
	for _, kw := range []string{"function", "class", "async", "abstract", "new"} {
		delete(names, kw)
	}
	for _, m := range jsExportList.FindAllStringSubmatch(src, -1) {
		for _, item := range strings.Split(m[1], ",") {
			// "local as public", "public: local", or just "name"
			item = strings.TrimPrefix(strings.TrimSpace(item), "type ")
			if _, local, ok := strings.Cut(item, ":"); ok {
				item = strings.TrimSpace(local)
			}
			if f := strings.Fields(item); len(f) > 0 {
				names[f[0]] = true
			}
		}
	}
	return names
}
