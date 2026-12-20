// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiffCommand(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	result := func(version string, confidence string) string {
		return `{"schema":"buhin/v1","technologies":[{"id":"react","name":"React","categories":[],"version":` + version + `,"confidence":` + confidence + `,"source":"rule","scope":"first-party","evidence":[]}]}` + "\n"
	}
	a := write("a.json", result(`"18.2.0"`, "0.9"))
	sameButConfidence := write("b.json", result(`"18.2.0"`, "0.5"))
	newer := write("c.json", result(`"18.3.1"`, "0.9"))
	two := write("two.json", result(`"1"`, "0.9")+result(`"2"`, "0.9"))
	other := write("other.json", `{"schema":"something/v1"}`)

	if code, out, _ := runCLI(t, "", "diff", a, sameButConfidence); code != exitOK || out != "" {
		t.Errorf("confidence only: exit %d, %q", code, out)
	}
	if code, out, _ := runCLI(t, "", "diff", a, newer); code != exitPartial || out != "~ React 18.2.0 -> 18.3.1\n" {
		t.Errorf("version change: exit %d, %q", code, out)
	}
	code, out, _ := runCLI(t, "", "diff", "--json", a, newer)
	if code != exitPartial || !strings.Contains(out, `"changed":[{"id":"react","name":"React","old_version":"18.2.0","new_version":"18.3.1"}]`) {
		t.Errorf("--json: exit %d, %s", code, out)
	}
	for _, bad := range []string{two, other, filepath.Join(dir, "missing.json")} {
		if code, _, stderr := runCLI(t, "", "diff", a, bad); code != exitUsage || stderr == "" {
			t.Errorf("%s: exit %d, %q", filepath.Base(bad), code, stderr)
		}
	}
}
