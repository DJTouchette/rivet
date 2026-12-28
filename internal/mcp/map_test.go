package mcp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	rivetctx "github.com/djtouchette/rivet/internal/context"
)

func TestMapReadsFreshAndReportsFailure(t *testing.T) {
	s := newTestServer(t)
	if _, isErr := toolText(t, s, "rivet.map", nil); !isErr {
		t.Error("a server with no code index should say so as an error")
	}

	dir := t.TempDir()
	files := []rivetctx.CodeFile{
		{Path: "src/orders/a.ts", Imports: []string{"src/billing/b.ts"}},
		{Path: "src/billing/b.ts"}, {Path: "src/new/c.ts"},
	}
	var indexErr error
	s.SetCodeIndex(dir, func() (rivetctx.CodeIndex, error) { return rivetctx.CodeIndex{Files: files}, indexErr })
	if text, isErr := toolText(t, s, "rivet.map", nil); isErr || !strings.Contains(text, "no domain docs") {
		t.Errorf("isErr=%v:\n%s", isErr, text)
	}

	// Docs written after startup show up without a restart.
	os.MkdirAll(filepath.Join(dir, "domains"), 0o755)
	for _, n := range []string{"orders", "billing"} {
		os.WriteFile(filepath.Join(dir, "domains", n+".md"), []byte("---\nrelated_paths: [\"src/"+n+"/**\"]\n---\n# "+n+"\n"), 0o644)
	}
	text, isErr := toolText(t, s, "rivet.map", nil)
	for _, want := range []string{"Lives in: src/orders/ (1 file)", "Depends on: billing", "Used by: orders", "- src/new/"} {
		if isErr || !strings.Contains(text, want) {
			t.Errorf("map lacks %q (isErr=%v):\n%s", want, isErr, text)
		}
	}

	indexErr = errors.New("index is gone")
	if text, isErr := toolText(t, s, "rivet.map", nil); !isErr || !strings.Contains(text, "index is gone") {
		t.Errorf("failed index: isErr=%v:\n%s", isErr, text)
	}
}
