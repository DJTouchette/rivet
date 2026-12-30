package vaulty

import (
	"io"
	"os"
	"strings"
	"testing"

	vaultyapp "github.com/djtouchette/vaulty/pkg/embedded"
)

// TestMain lets this test binary stand in for rivet: re-executed with "vaulty"
// as its first argument, it runs the real embedded command tree.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "vaulty" {
		if len(os.Args) == 3 && os.Args[2] == "test-exit-3" {
			os.Exit(3) // what vaulty exec does when the command it ran exits 3
		}
		cmd := vaultyapp.NewCommand("test")
		cmd.SetArgs(os.Args[2:])
		if cmd.Execute() != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func newVault(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VAULTY_IDENTITY", "")
	t.Setenv("VAULTY_PASSPHRASE", "test-passphrase")
	for _, args := range [][]string{{"init"}, {"set", "API_KEY", "--value", "raw-secret-value"}} {
		if out, errOut, code, err := Run(args); err != nil || code != 0 {
			t.Fatalf("%v: code %d err %v\n%s%s", args, code, err, out, errOut)
		}
	}
}

// Vaulty prints with fmt.Print. Whatever it writes has to come back to the
// caller and none of it may reach the host's stdout, which carries MCP.
func TestRunCapturesOutputAndLeavesHostStdoutAlone(t *testing.T) {
	newVault(t)

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	host := os.Stdout
	os.Stdout = w
	out, errOut, code, runErr := Run([]string{"list"})
	os.Stdout = host
	w.Close()
	leaked, _ := io.ReadAll(r)

	if runErr != nil || code != 0 {
		t.Fatalf("list: code %d err %v stderr %q", code, runErr, errOut)
	}
	if !strings.Contains(out, "API_KEY") {
		t.Errorf("output not captured: %q", out)
	}
	if len(leaked) > 0 {
		t.Errorf("wrote %q to the host's stdout", leaked)
	}
}

func TestRunSurvivesOsExitAndKeepsTheCode(t *testing.T) {
	if _, _, code, err := Run([]string{"test-exit-3"}); err != nil || code != 3 {
		t.Fatalf("code %d err %v, want 3", code, err)
	}
}

// With no passphrase to hand vaulty prompts. It must fail with a reason, not
// read the host's stdin.
func TestRunWithoutPassphraseFailsWithAReason(t *testing.T) {
	newVault(t)
	t.Setenv("VAULTY_PASSPHRASE", "")

	_, errOut, code, err := Run([]string{"list"})
	if err != nil || code == 0 {
		t.Fatalf("code %d err %v, want a failure", code, err)
	}
	if !strings.Contains(errOut, "passphrase") {
		t.Errorf("stderr does not say why: %q", errOut)
	}
}

func TestRunNeverRevealsSecrets(t *testing.T) {
	newVault(t)

	for _, flag := range []string{"--reveal", "--reveal=true"} {
		out, errOut, code, err := Run([]string{"export-env", flag})
		if err != nil || code == 0 {
			t.Errorf("%s: code %d err %v, want a refusal", flag, code, err)
		}
		if strings.Contains(out+errOut, "raw-secret-value") {
			t.Errorf("%s returned the raw secret", flag)
		}
	}
	if out, _, code, _ := Run([]string{"export-k8s", "--name", "x", "--reveal"}); code == 0 || strings.Contains(out, "API_KEY") {
		t.Errorf("export-k8s --reveal should be refused too: code %d out %q", code, out)
	}
	if out, _, code, _ := Run([]string{"export-env"}); code != 0 || !strings.Contains(out, "API_KEY=") {
		t.Errorf("redacted export should still work: code %d out %q", code, out)
	}
}
