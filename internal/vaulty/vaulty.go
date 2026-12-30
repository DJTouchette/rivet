// Package vaulty runs the embedded github.com/djtouchette/vaulty command tree
// on behalf of the MCP server and `rivet project run`.
package vaulty

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// executable locates the binary that hosts the `vaulty` command tree: rivet
// itself. Tests point it at their own binary.
var executable = os.Executable

// Run executes a vaulty command and captures its output. The args slice holds
// the subcommand and its arguments (e.g. ["list"]).
//
// It runs `rivet vaulty <args>` as a child process, not in-process like
// witness. Vaulty's commands print with fmt.Print, prompt on os.Stdin and, for
// a failing `exec`, call os.Exit. cobra's SetOut/SetErr intercept none of that.
// Under `rivet serve` stdin and stdout ARE the MCP stream, so in-process those
// commands wrote over the protocol, swallowed the client's next request as a
// passphrase, and ended the server. A child process with its own pipes and no
// stdin contains all three.
func Run(args []string) (stdout, stderr string, exitCode int, err error) {
	if revealsSecrets(args) {
		return "", "vaulty: --reveal prints raw secret values, so it is not available to agents. " +
			"A person can run 'rivet vaulty " + args[0] + " --reveal' in a terminal.\n", 1, nil
	}

	bin, err := executable()
	if err != nil {
		return "", "", 1, fmt.Errorf("locating the rivet binary: %w", err)
	}

	cmd := exec.Command(bin, append([]string{"vaulty"}, args...)...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdin = nil // the null device: a prompt fails at once instead of blocking
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	if runErr := cmd.Run(); runErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(runErr, &exitErr) {
			return "", "", 1, fmt.Errorf("running vaulty: %w", runErr)
		}
		return outBuf.String(), errBuf.String(), exitErr.ExitCode(), nil
	}
	return outBuf.String(), errBuf.String(), 0, nil
}

// revealsSecrets reports whether args would return raw secret values. The point
// of vaulty is that an agent can use a secret without seeing it.
func revealsSecrets(args []string) bool {
	if len(args) == 0 || !strings.HasPrefix(args[0], "export") {
		return false
	}
	for _, a := range args[1:] {
		if a == "--reveal" || strings.HasPrefix(a, "--reveal=") {
			return true
		}
	}
	return false
}
