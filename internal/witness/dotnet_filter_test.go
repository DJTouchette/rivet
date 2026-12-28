package witness

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Since v0.7.0 witness narrows a C# test project to the classes a change can
// reach, and says so with coverage "selection". That must arrive intact: read as
// "suites", a narrowed run looks like proof that every test passed.
func TestNarrowedDotnetPlanReportsSelectionCoverage(t *testing.T) {
	t.Chdir(dotnetRepo(t))

	plan := dotnetPlan(t, "src/Shop/Money.cs")
	if plan.Status != "ready" || plan.Coverage != "selection" {
		t.Errorf("status = %q, coverage = %q, want ready and selection", plan.Status, plan.Coverage)
	}
	if len(plan.Commands) != 1 {
		t.Fatalf("commands = %+v, want one", plan.Commands)
	}
	argv := plan.Commands[0].Argv
	if len(argv) != 5 || argv[3] != "--filter" {
		t.Fatalf("argv = %q, want a --filter", argv)
	}
	for _, class := range []string{"MoneyFormatTests", "MoneyMathTests"} {
		if !strings.Contains(argv[4], class) {
			t.Errorf("filter %q drops %s, which uses the changed type", argv[4], class)
		}
	}
	if strings.Contains(argv[4], "TaxTests") {
		t.Errorf("filter %q runs a class the change cannot reach", argv[4])
	}
}

// A project file affects every test in it, so nothing may be narrowed.
func TestWholeDotnetPlanStillReportsSuitesCoverage(t *testing.T) {
	t.Chdir(dotnetRepo(t))

	plan := dotnetPlan(t, "src/Shop/Shop.csproj")
	if plan.Coverage != "suites" {
		t.Errorf("coverage = %q, want suites", plan.Coverage)
	}
	for _, c := range plan.Commands {
		if strings.Contains(strings.Join(c.Argv, " "), "--filter") {
			t.Errorf("argv = %q, want the whole project", c.Argv)
		}
	}
}

// witness.run hands its lines to an agent's shell, and a class filter joins
// names with "|". Unquoted, that is a pipe: the first class would run and the
// rest would be launched as commands. sh is asked rather than the quoting style
// being matched, because sh is what decides.
func TestNarrowedDotnetCommandSurvivesTheShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	t.Chdir(dotnetRepo(t))

	want := dotnetPlan(t, "src/Shop/Money.cs").Commands[0].Argv
	if !strings.Contains(strings.Join(want, " "), "|") {
		t.Fatalf("argv = %q has no |, so this proves nothing", want)
	}
	stdout, stderr, code, err := Run([]string{"select", "--format", "exec", "src/Shop/Money.cs"})
	if err != nil || code != 0 {
		t.Fatalf("select: err %v, exit %d, stderr %s", err, code, stderr)
	}
	line := strings.TrimSpace(stdout)
	out, err := exec.Command(sh, "-c", `dotnet() { printf '%s\n' dotnet "$@"; }; `+line).CombinedOutput()
	if err != nil {
		t.Fatalf("sh rejected %q: %v\n%s", line, err, out)
	}
	if got := strings.TrimSpace(string(out)); got != strings.Join(want, "\n") {
		t.Errorf("the shell saw:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

type testPlan struct {
	Status   string `json:"status"`
	Coverage string `json:"coverage"`
	Commands []struct {
		Argv []string `json:"argv"`
	} `json:"commands"`
}

func dotnetPlan(t *testing.T, changed string) testPlan {
	t.Helper()
	stdout, stderr, code, err := Run([]string{"select", "--format", "plan", changed})
	if err != nil || code != 0 {
		t.Fatalf("select: err %v, exit %d, stderr %s", err, code, stderr)
	}
	var plan testPlan
	if err := json.Unmarshal([]byte(stdout), &plan); err != nil {
		t.Fatalf("plan is not JSON: %v\n%s", err, stdout)
	}
	return plan
}

func dotnetRepo(t *testing.T) string {
	t.Helper()
	const props = `<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><TargetFramework>net8.0</TargetFramework></PropertyGroup>`
	test := func(class, typ string) string {
		return "using Xunit;\nnamespace Shop.Tests;\npublic class " + class +
			" { [Fact] public void Works() { Assert.Equal(1, new " + typ + "().Value); } }\n"
	}
	files := map[string]string{
		"src/Shop/Shop.csproj": props + `</Project>`,
		"src/Shop/Money.cs":    "namespace Shop; public class Money { public int Value => 1; }\n",
		"src/Shop/Tax.cs":      "namespace Shop; public class Tax { public int Value => 1; }\n",
		"tests/Shop.Tests/Shop.Tests.csproj": props + `<ItemGroup>` +
			`<PackageReference Include="Microsoft.NET.Test.Sdk" Version="17.8.0"/>` +
			`<PackageReference Include="xunit" Version="2.6.0"/>` +
			`<ProjectReference Include="../../src/Shop/Shop.csproj"/></ItemGroup></Project>`,
		"tests/Shop.Tests/MoneyFormatTests.cs": test("MoneyFormatTests", "Money"),
		"tests/Shop.Tests/MoneyMathTests.cs":   test("MoneyMathTests", "Money"),
		"tests/Shop.Tests/TaxTests.cs":         test("TaxTests", "Tax"),
	}
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Skipf("git init: %v\n%s", err, out)
	}
	return dir
}
