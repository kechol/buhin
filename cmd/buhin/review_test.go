// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/config"
)

const proposedRule = `# Proposed by AI for ExampleChat from the bundle b.
schema: buhin.rule/v1
id: %s
name: ExampleChat
categories: [live-chat]
detect:
  any:
    - id: ai-1
      in: html.script.src
      contains: 'widget.chat.example/v2/'
provenance:
  origin: ai-proposed
  license: GPL-3.0
`

func writeProposal(t *testing.T, id string) string {
	t.Helper()
	if err := os.MkdirAll(proposedDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(proposedDir(), id+".yaml")
	if err := os.WriteFile(path, []byte(strings.Replace(proposedRule, "%s", id, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func reviewWith(t *testing.T, answers string, edit func(string) error) string {
	t.Helper()
	rs, err := loadRules()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	r := &reviewer{in: bufio.NewReader(strings.NewReader(answers)), out: &out, cats: rs.categories, edit: edit}
	if err := r.run(true); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestRulesReview(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	approved := writeProposal(t, "examplechat")
	rejected := writeProposal(t, "otherchat")
	out := reviewWith(t, "a\nr\n", nil)
	for _, want := range []string{"# Proposed by AI for ExampleChat", "\nschema: buhin.rule/v1\nid: examplechat\n", "check: ok", "approved: " + filepath.Join(config.UserRulesDir(), "examplechat.yaml"), "rejected: " + rejected} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, p := range []string{approved, rejected} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s is still proposed", p)
		}
	}
	// The approved rule judges the next scan.
	_, scan, stderr := runCLI(t, "", "scan", chatBundle(t), "--json")
	if !strings.Contains(scan, `"id":"examplechat"`) {
		t.Errorf("approved rule not used:\n%s%s", scan, stderr)
	}
}

func TestRulesReviewEdit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := writeProposal(t, "examplechat")
	broken := strings.Replace(strings.Replace(proposedRule, "%s", "examplechat", 1), "[live-chat]", "[no-such-category]", 1)
	if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	edited := 0
	fix := func(p string) error {
		edited++
		return os.WriteFile(p, []byte(strings.Replace(proposedRule, "%s", "examplechat", 1)), 0o644)
	}
	out := reviewWith(t, "a\ne\na\n", fix)
	if edited != 1 || !strings.Contains(out, "not approved: ") || !strings.Contains(out, "approved: ") {
		t.Errorf("edited %d times:\n%s", edited, out)
	}
	if _, err := os.Stat(filepath.Join(config.UserRulesDir(), "examplechat.yaml")); err != nil {
		t.Error("the edited proposal was not approved")
	}
}

func TestRulesReviewKeepsUserRules(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := writeProposal(t, "examplechat")
	user := filepath.Join(config.UserRulesDir(), "examplechat.yaml")
	if err := os.WriteFile(user, []byte("kept"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := reviewWith(t, "a\ns\n", nil)
	if !strings.Contains(out, "exists; edit the proposal or reject it") {
		t.Errorf("output:\n%s", out)
	}
	if data, _ := os.ReadFile(user); string(data) != "kept" {
		t.Error("an existing user rule was replaced")
	}
	if _, err := os.Stat(path); err != nil {
		t.Error("a skipped proposal was removed")
	}
}

func TestRulesReviewLists(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	code, out, _ := runCLI(t, "", "rules", "review")
	if code != exitOK || !strings.Contains(out, "no proposals in ") {
		t.Errorf("exit %d: %s", code, out)
	}
	path := writeProposal(t, "examplechat")
	code, out, _ = runCLI(t, "a\n", "rules", "review")
	if code != exitOK || out != path+"\tok\n" {
		t.Errorf("exit %d: %q", code, out)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error("review off a terminal changed a proposal")
	}
}
