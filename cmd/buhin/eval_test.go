// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bufio"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// evalBundle holds technologies no distributed rule knows; evalExpected
// are their names.
var (
	evalBundle   = filepath.Join(goldenDir, "unlisted-widgets", "bundle")
	evalExpected = []string{"ExampleChat", "QuillCache"}
)

// recordedLLM answers from testdata/ai/unlisted-widgets.json: the
// identification, or the proposal for the technology a rule request names.
func recordedLLM(t *testing.T) *httptest.Server {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ai", "unlisted-widgets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Identify json.RawMessage            `json:"identify"`
		Propose  map[string]json.RawMessage `json:"propose"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	ruleFor := regexp.MustCompile(`Write a rule for the technology "([^"]+)"`)
	return llmServer(t, func(_, user string) string {
		if m := ruleFor.FindStringSubmatch(user); m != nil {
			return string(rec.Propose[m[1]])
		}
		if !strings.Contains(user, "e6 | ") || !strings.Contains(user, "e11 | ") {
			t.Errorf("the recorded answer does not fit the prompt:\n%s", user)
		}
		return string(rec.Identify)
	})
}

// recall is how many of evalExpected a scan of evalBundle detects, and
// with which sources.
func recall(t *testing.T, args ...string) (int, []string) {
	t.Helper()
	code, out, stderr := runCLI(t, "", slices.Concat([]string{"scan", evalBundle, "--json"}, args)...)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var r struct {
		Technologies []struct{ Name, Source string } `json:"technologies"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	found, sources := 0, []string{}
	for _, d := range r.Technologies {
		if slices.Contains(evalExpected, d.Name) {
			found++
			sources = append(sources, d.Name+":"+d.Source)
		}
	}
	return found, sources
}

// TestEvalUnlistedTechnologies runs the v0.3 loop on the evaluation set
// with recorded answers: rules alone miss the unlisted technologies, --ai
// finds them, and proposals approved in review let the rules find them
// without AI while no other golden bundle matches the new rules.
func TestEvalUnlistedTechnologies(t *testing.T) {
	aiConfig(t, recordedLLM(t))
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	n := len(evalExpected)

	rulesOnly, _ := recall(t)
	withAI, aiSources := recall(t, "--ai", "--no-cache")
	if rulesOnly != 0 || withAI != n || slices.ContainsFunc(aiSources, func(s string) bool { return !strings.HasSuffix(s, ":ai") }) {
		t.Fatalf("recall rules %d/%d, --ai %d/%d %v", rulesOnly, n, withAI, n, aiSources)
	}

	code, out, stderr := runCLI(t, "", "rules", "propose", evalBundle, "--negative", goldenDir)
	if code != exitOK || strings.Count(out, "proposed ") != n {
		t.Fatalf("propose exit %d:\n%s%s", code, out, stderr)
	}
	rs, err := loadRules()
	if err != nil {
		t.Fatal(err)
	}
	var review strings.Builder
	rv := &reviewer{in: bufio.NewReader(strings.NewReader(strings.Repeat("a\n", n))), out: &review, cats: rs.categories}
	if err := rv.run(true); err != nil || strings.Count(review.String(), "approved: ") != n {
		t.Fatalf("review: %v\n%s", err, review.String())
	}

	withRules, ruleSources := recall(t)
	if withRules != n || slices.ContainsFunc(ruleSources, func(s string) bool { return !strings.HasSuffix(s, ":rule") }) {
		t.Fatalf("recall after review %d/%d %v", withRules, n, ruleSources)
	}
	t.Logf("recall on %s: rules %d/%d, --ai %d/%d, rules after propose and review %d/%d", evalBundle, rulesOnly, n, withAI, n, withRules, n)

	sites, err := os.ReadDir(goldenDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sites {
		if s.Name() == "unlisted-widgets" {
			continue
		}
		_, out, _ := runCLI(t, "", "scan", filepath.Join(goldenDir, s.Name(), "bundle"), "--json")
		for _, id := range []string{`"id":"examplechat"`, `"id":"quillcache"`} {
			if strings.Contains(out, id) {
				t.Errorf("an approved rule detects %s in %s", id, s.Name())
			}
		}
	}
}
