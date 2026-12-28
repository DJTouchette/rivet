package recon

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	rivetctx "github.com/djtouchette/rivet/internal/context"
)

func project(t *testing.T, files map[string]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	for p, body := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func byPath(files []rivetctx.CodeFile) map[string]rivetctx.CodeFile {
	m := make(map[string]rivetctx.CodeFile)
	for _, f := range files {
		m[f.Path] = f
	}
	return m
}

var polyglot = map[string]string{
	"go.mod":                 "module example.com/app\n\ngo 1.25\n",
	"api/api.go":             "package api\n\nimport \"example.com/app/store\"\n\ntype Server struct{}\n\nfunc (s *Server) Run() { store.Open() }\n\nfunc helper() {}\n",
	"api/api_test.go":        "package api\n\nfunc TestX() {}\n",
	"store/store.go":         "package store\n\nfunc Open() {}\n\nvar Default = 1\n",
	"store/keys.go":          "package store\n\nconst Key = 1\n\nconst hidden = 2\n",
	"web/cart.ts":            "import { fmt } from \"./money\";\nexport interface Cart { id: string }\nexport const useCart = () => fmt(1);\nfunction hidden() {}\n",
	"web/money.ts":           "function fmt(n: number) { return n }\nfunction inner() {}\nexport { fmt };\n",
	"web/index.ts":           "export * from \"./cart\";\n",
	"web/vite.config.ts":     "export default {};\n",
	"web/api.d.ts":           "export interface Gen {}\n",
	"web/tests/util.ts":      "export const u = 1;\n",
	"svc/Billing/Invoice.cs": "namespace Acme.Billing;\npublic class Invoice { public int Total() => 1; }\ninternal class Hidden {}\n",
	"svc/Orders/Order.cs":    "using Acme.Billing;\nnamespace Acme.Orders;\npublic class Order { private Invoice i; }\n",
	"tools/gen.py":           "def go():\n    pass\n",
}

func TestCodeFiles(t *testing.T) {
	project(t, polyglot)
	got := byPath(codeFiles(t, "tools/**"))
	want := map[string][]string{
		"api/api.go": {"Server"}, "store/store.go": {"Open"}, "store/keys.go": {"Key"},
		"web/cart.ts": {"Cart", "useCart"}, "web/money.ts": {"fmt"}, "web/index.ts": nil,
		"svc/Billing/Invoice.cs": {"Invoice"}, "svc/Orders/Order.cs": {"Order"},
	}
	for p, syms := range want {
		f, ok := got[p]
		if !ok {
			t.Errorf("%s is missing", p)
		} else if !reflect.DeepEqual(f.Symbols, syms) {
			t.Errorf("%s exports %v, want %v", p, f.Symbols, syms)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("%s should be left out", p)
		}
	}
	for from, to := range map[string]string{
		"api/api.go": "store/store.go", "web/cart.ts": "web/money.ts",
		"web/index.ts": "web/cart.ts", "svc/Orders/Order.cs": "svc/Billing/Invoice.cs",
	} {
		found := false
		for _, i := range got[from].Imports {
			found = found || i == to
		}
		if !found {
			t.Errorf("%s imports %v, want %s among them", from, got[from].Imports, to)
		}
	}
}

func codeFiles(t *testing.T, ignore ...string) []rivetctx.CodeFile {
	t.Helper()
	idx, err := CodeFiles(ignore, false)
	if err != nil {
		t.Fatal(err)
	}
	return idx.Files
}

// Inside a repository git decides what is a project file; the answer must not
// change with that.
func TestCodeFilesSameInsideGit(t *testing.T) {
	project(t, polyglot)
	plain := codeFiles(t)
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git: %s", out)
	}
	os.WriteFile(".gitignore", []byte("ignored/\n"), 0o644)
	os.MkdirAll("ignored", 0o755)
	os.WriteFile("ignored/x.go", []byte("package x\n"), 0o644)
	if inGit := codeFiles(t); !reflect.DeepEqual(plain, inGit) {
		t.Errorf("answers differ:\n%+v\n%+v", plain, inGit)
	}
}

// What a machine that has been indexing all along says about a tree must be
// what a fresh checkout says, or CI fails docs that were just refreshed. Each
// edit here changes what an UNCHANGED file's import resolves to, which recon's
// incremental refresh misses.
func TestCodeFilesMatchFreshCheckout(t *testing.T) {
	project(t, polyglot)
	os.Remove("web/money.ts")
	codeFiles(t)
	if _, _, _, err := Run([]string{"overview"}); err != nil { // warm the shared cache too
		t.Fatal(err)
	}
	for name, edit := range map[string]func(){
		"file added to an imported package": func() { os.WriteFile("store/new.go", []byte("package store\n\nfunc New() {}\n"), 0o644) },
		"missing import target appears":     func() { os.WriteFile("web/money.ts", []byte("export function fmt() {}\n"), 0o644) },
		"namespace moves": func() {
			os.WriteFile("svc/Billing/Invoice.cs", []byte("namespace Acme.Invoicing;\npublic class Invoice {}\n"), 0o644)
		},
	} {
		edit()
		warm := codeFiles(t)
		if again := codeFiles(t); !reflect.DeepEqual(warm, again) {
			t.Errorf("%s: the saved answer differs from the first", name)
		}
		os.RemoveAll(".rivet")
		if fresh := codeFiles(t); !reflect.DeepEqual(warm, fresh) {
			t.Errorf("%s: warm and fresh differ:\n%+v\n%+v", name, warm, fresh)
		}
	}
	found := false
	for _, i := range byPath(codeFiles(t))["web/cart.ts"].Imports {
		found = found || i == "web/money.ts"
	}
	if !found {
		t.Error("the import whose target appeared later never resolved")
	}
}

func TestCodeFilesQuickSaysItLags(t *testing.T) {
	project(t, map[string]string{"go.mod": "module x\n"})
	os.MkdirAll("a", 0o755)
	for i := 0; i <= quickAbove; i++ {
		os.WriteFile(fmt.Sprintf("a/f%d.go", i), []byte("package a\n"), 0o644)
	}
	quick, err := CodeFiles(nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if !quick.Lagging || len(quick.Files) != quickAbove+1 {
		t.Errorf("lagging=%v with %d files", quick.Lagging, len(quick.Files))
	}
	exact, err := CodeFiles(nil, false)
	if err != nil || exact.Lagging {
		t.Fatalf("lagging=%v err=%v", exact.Lagging, err)
	}
	// Nothing changed since the full index, so quick now gets the exact answer.
	if quick, err = CodeFiles(nil, true); err != nil || quick.Lagging {
		t.Errorf("lagging=%v err=%v", quick.Lagging, err)
	}
}

func TestJSExports(t *testing.T) {
	got := jsExports("export default function Page() {}\nexport async function load() {}\nexport abstract class A {}\nexport const enum E {}\nexport { a as b, type T };\nexport default memo(View);\nmodule.exports = { x, y: z };\nexports.q = r;\nconst no = 1;\n// export const commented = 1\n")
	want := map[string]bool{"Page": true, "load": true, "A": true, "E": true, "a": true, "T": true, "View": true, "x": true, "z": true, "r": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}
