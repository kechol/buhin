// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func runCLI(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = run(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func TestHelpListsCommands(t *testing.T) {
	code, out, _ := runCLI(t, "", "--help")
	if code != exitOK {
		t.Fatalf("exit code %d", code)
	}
	for _, c := range []string{"scan", "diff", "rules", "mcp", "doctor", "version"} {
		if !strings.Contains(out, "\n  "+c+" ") {
			t.Errorf("help does not list %q:\n%s", c, out)
		}
	}
	if strings.Contains(out, "completion") {
		t.Errorf("help lists the completion command")
	}
}

func TestRulesHelpHidesMaintainerCommands(t *testing.T) {
	_, out, _ := runCLI(t, "", "rules", "--help")
	for _, c := range []string{"update", "check", "show", "propose", "review"} {
		if !strings.Contains(out, "\n  "+c+" ") {
			t.Errorf("rules help does not list %q", c)
		}
	}
	for _, c := range []string{"import", "build"} {
		if strings.Contains(out, "\n  "+c+" ") {
			t.Errorf("rules help lists hidden %q", c)
		}
	}
}

func TestScanHelpListsEveryOption(t *testing.T) {
	_, out, _ := runCLI(t, "", "scan", "--help")
	for _, f := range []string{"--render", "--active", "--ai", "--dry-run", "--json", "-v,", "--save", "-i,", "-H,", "-c,", "--timeout", "--no-cache", "--insecure", "--allow-private"} {
		if !strings.Contains(out, f) {
			t.Errorf("scan help lacks %s", f)
		}
	}
}

func TestUsageErrorsExitTwo(t *testing.T) {
	for _, args := range [][]string{
		{"scan"},
		{"--no-such-flag", "example.com"},
		{"diff", "a.json"},
		{"version", "extra"},
		{"example.com", "--dry-run"},
		{"example.com", "-H", "no-colon"},
		{"example.com", "-c", "0"},
	} {
		if code, _, _ := runCLI(t, "", args...); code != exitUsage {
			t.Errorf("%v: exit code %d, want %d", args, code, exitUsage)
		}
	}
}

func TestVersion(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	code, out, _ := runCLI(t, "", "version")
	if code != exitOK || !strings.HasPrefix(out, "buhin dev\nrules ") || !strings.HasSuffix(out, "rules, embedded)\n") {
		t.Fatalf("got %d %q", code, out)
	}
}

func TestRouteArgs(t *testing.T) {
	root := newRootCmd(nil, nil, nil)
	cases := map[string][]string{
		"example.com":        {"scan", "example.com"},
		"--json example.com": {"scan", "--json", "example.com"},
		"scan example.com":   {"scan", "example.com"},
		"rules check":        {"rules", "check"},
		"--help":             {"--help"},
	}
	for in, want := range cases {
		if got := routeArgs(root, strings.Fields(in)); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
}

func TestTargetsFromStdin(t *testing.T) {
	o := &scanOptions{inputFile: "-"}
	got, err := o.targets([]string{"a.example"}, strings.NewReader("# list\n\nb.example\n  c.example  \n#d.example\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.example", "b.example", "c.example"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, err := (&scanOptions{inputFile: "-"}).targets(nil, strings.NewReader("# only comments\n")); err == nil {
		t.Fatal("empty list accepted")
	}
}
