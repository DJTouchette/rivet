package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(t *testing.T, args ...string) error {
	t.Helper()
	cmd := NewRootCmd("test")
	cmd.SetArgs(args)
	return cmd.Execute()
}

// The whole loop a project goes through: scaffold writes the section, the code
// moves on, lint fails, refresh fixes it and touches nothing else.
func TestStructureLoop(t *testing.T) {
	t.Chdir(t.TempDir())
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".rivet/config.yaml", "context:\n  structure_ignore: [\"src/orders/scratch/**\"]\n")
	write("src/orders/cart.ts", "import { charge } from \"../billing/charge\";\nexport class Cart { pay() { charge() } }\n")
	write("src/orders/a.ts", "export const a = 1;\n")
	write("src/orders/b.ts", "export const b = 1;\n")
	write("src/billing/charge.ts", "export function charge() {}\n")
	write("src/billing/c.ts", "export const c = 1;\n")
	write("src/billing/d.ts", "export const d = 1;\n")

	if err := runCLI(t, "context", "scaffold"); err != nil {
		t.Fatal(err)
	}
	doc := ".rivet/context/domains/orders.md"
	read := func() string {
		b, err := os.ReadFile(doc)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if s := read(); !strings.Contains(s, "**Depends on:** billing") || !strings.Contains(s, "- `cart.ts`: `Cart`") {
		t.Fatalf("scaffolded doc has no usable structure:\n%s", s)
	}
	if err := runCLI(t, "context", "lint"); err != nil {
		t.Fatalf("fresh scaffold fails lint: %v", err)
	}

	write("src/orders/scratch/x.ts", "export const x = 1;\n")
	if err := runCLI(t, "context", "lint"); err != nil {
		t.Fatalf("an ignored file made the section stale: %v", err)
	}

	mine := strings.Replace(read(), "## Overview\n", "## Overview\n\nMine.\n", 1)
	write(doc, mine)
	write("src/orders/refund.ts", "export function refund() {}\n")
	if err := runCLI(t, "context", "lint"); !errors.Is(err, errLintFailed) {
		t.Fatalf("lint after adding a file = %v, want failure", err)
	}
	if err := runCLI(t, "context", "refresh", "--dry-run"); err != nil || read() != mine {
		t.Fatalf("dry run wrote or failed: %v", err)
	}
	if err := runCLI(t, "context", "refresh"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Replace(read(), "- `refund.ts`: `refund`\n", "", 1); got != mine {
		t.Errorf("refresh changed more than the new line:\n%s", got)
	}
	if err := runCLI(t, "context", "lint"); err != nil {
		t.Errorf("lint after refresh: %v", err)
	}
	if err := runCLI(t, "context", "refresh", "nope"); err == nil {
		t.Error("refreshing an unknown domain succeeded")
	}
}
