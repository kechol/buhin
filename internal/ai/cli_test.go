// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kechol/buhin/internal/config"
)

// fakeCLI puts on PATH an executable named exe that prints the recorded
// events of fixture and exits with code, keeping its arguments, standard
// input and working directory in the returned directory. script, when
// set, replaces the body that prints the fixture, which is in $EVENTS;
// it may record more in $REC.
func fakeCLI(t *testing.T, exe, fixture string, code int, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake CLI is a shell script")
	}
	bin, rec := t.TempDir(), t.TempDir()
	events, err := filepath.Abs(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	if script == "" {
		script = `cat "$EVENTS"`
	}
	body := "#!/bin/sh\n" +
		"EVENTS='" + events + "'\nREC='" + rec + "'\n" +
		"if [ \"$1\" = --version ]; then echo '9.9.9 (Fake)'; exit 0; fi\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + rec + "/args'\n" +
		"pwd > '" + rec + "/pwd'\n" +
		"ls -A > '" + rec + "/ls'\n" +
		"if [ -n \"$(ls -A ..)\" ]; then ls -A .. > '" + rec + "/parent'; fi\n" +
		"cat > '" + rec + "/stdin'\n" +
		"echo 'first error line' >&2\necho 'second error line' >&2\n" +
		script + "\n" +
		"exit " + string(rune('0'+code)) + "\n"
	if err := os.WriteFile(filepath.Join(bin, exe), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	// The system directories serve the script's commands; a real claude or
	// codex lives elsewhere.
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	return rec
}

func readRec(t *testing.T, rec, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(rec, name))
	if err != nil {
		t.Fatalf("the fake CLI did not record %s: %v", name, err)
	}
	return string(data)
}

func cliProviderFor(t *testing.T, provider, model string) Provider {
	t.Helper()
	p, err := NewProvider(&config.AISettings{Provider: provider, Model: model})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// hasArgs reports whether want appears in args as consecutive arguments.
func hasArgs(args []string, want ...string) bool {
	for i := range args {
		if i+len(want) <= len(args) && slices.Equal(args[i:i+len(want)], want) {
			return true
		}
	}
	return false
}

func TestClaudeCodeProvider(t *testing.T) {
	rec := fakeCLI(t, "claude", "claude-ok.jsonl", 0, "")
	req := testRequest()
	resp, err := Complete(context.Background(), cliProviderFor(t, "claude-code", "test-model"), req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(resp.JSON), `"Acme Chat"`) {
		t.Errorf("answer %s", resp.JSON)
	}
	if resp.InputTokens != 2+968+823 || resp.OutputTokens != 1032 || resp.Model != "claude-haiku-5-5" {
		t.Errorf("tokens %d/%d, model %q", resp.InputTokens, resp.OutputTokens, resp.Model)
	}
	args := strings.Split(strings.TrimSuffix(readRec(t, rec, "args"), "\n"), "\n")
	schema, _ := compactSchema(req.Schema)
	for _, want := range [][]string{
		{"-p"}, {"--output-format", "stream-json"}, {"--json-schema", schema},
		{"--system-prompt", req.System}, {"--tools", ""}, {"--strict-mcp-config"},
		{"--setting-sources", ""}, {"--no-session-persistence"}, {"--model", "test-model"},
	} {
		if !hasArgs(args, want...) {
			t.Errorf("arguments lack %q: %q", want, args)
		}
	}
	stdin := readRec(t, rec, "stdin")
	if !strings.HasPrefix(stdin, "<evidence>\ne17 | html.script.src |") || strings.Contains(stdin, req.System) {
		t.Errorf("standard input %q", stdin)
	}
	checkEmptyWorkDir(t, rec)
}

// The CLI runs in an empty directory of its own, apart from any file buhin
// hands it (spec §8.6).
func checkEmptyWorkDir(t *testing.T, rec string) {
	t.Helper()
	wd, _ := os.Getwd()
	if pwd := strings.TrimSpace(readRec(t, rec, "pwd")); pwd == wd {
		t.Errorf("the CLI ran in the current directory %s", pwd)
	}
	if ls := readRec(t, rec, "ls"); ls != "" {
		t.Errorf("the working directory holds %q", ls)
	}
}

func TestCodexProvider(t *testing.T) {
	rec := fakeCLI(t, "codex", "codex-ok.jsonl", 0, "")
	req := testRequest()
	resp, err := Complete(context.Background(), cliProviderFor(t, "codex", "test-model"), req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(resp.JSON), `"Acme Chat"`) {
		t.Errorf("answer %s", resp.JSON)
	}
	if resp.InputTokens != 15101 || resp.OutputTokens != 115 || resp.Model != "" {
		t.Errorf("tokens %d/%d, model %q", resp.InputTokens, resp.OutputTokens, resp.Model)
	}
	args := strings.Split(strings.TrimSuffix(readRec(t, rec, "args"), "\n"), "\n")
	for _, want := range [][]string{
		{"exec", "--json"}, {"--sandbox", "read-only"}, {"--ephemeral"}, {"--ignore-user-config"},
		{"--ignore-rules"}, {"--disable", "shell_tool"}, {"--disable", "unified_exec"}, {"--disable", "apps"},
		{"--disable", "plugins"}, {"--disable", "browser_use"}, {"--disable", "in_app_browser"},
		{"-c", `web_search="disabled"`}, {"-m", "test-model"},
	} {
		if !hasArgs(args, want...) {
			t.Errorf("arguments lack %q: %q", want, args)
		}
	}
	if i := slices.Index(args, "--output-schema"); i < 0 || filepath.Base(args[i+1]) != "schema.json" {
		t.Errorf("no schema file in %q", args)
	}
	if !strings.Contains(readRec(t, rec, "parent"), "schema.json") {
		t.Error("the schema file is not beside the working directory")
	}
	if args[len(args)-1] != "-" {
		t.Errorf("the prompt is not read from standard input: %q", args)
	}
	if stdin := readRec(t, rec, "stdin"); !strings.HasPrefix(stdin, req.System+"\n\n<evidence>\n") {
		t.Errorf("standard input %q", stdin)
	}
	checkEmptyWorkDir(t, rec)
}

// Without a model the CLI picks its default, and buhin passes no model.
func TestCLIProviderDefaultModel(t *testing.T) {
	for provider, exe := range cliExes {
		rec := fakeCLI(t, exe, exe+"-ok.jsonl", 0, "")
		if _, err := Complete(context.Background(), cliProviderFor(t, provider, ""), testRequest()); err != nil {
			t.Fatal(err)
		}
		args := strings.Split(readRec(t, rec, "args"), "\n")
		if slices.Contains(args, "--model") || slices.Contains(args, "-m") {
			t.Errorf("%s: a model was passed: %q", provider, args)
		}
	}
}

// A tool in the events stops the CLI at once and rejects the answer,
// however valid it is (spec §8.5, §8.6). The fake CLI goes on running
// after the events, as a CLI running the tool would.
func TestCLIProviderRejectsToolCalls(t *testing.T) {
	for _, c := range []struct{ provider, fixture, want string }{
		{"claude-code", "claude-tool.jsonl", "tool: Bash"},
		{"claude-code", "claude-tools-offered.jsonl", "Bash is offered"},
		{"codex", "codex-tool.jsonl", "tool: command_execution"},
	} {
		fakeCLI(t, cliExes[c.provider], c.fixture, 0, `cat "$EVENTS"; exec sleep 30`)
		start := time.Now()
		_, err := Complete(context.Background(), cliProviderFor(t, c.provider, "m"), testRequest())
		if !errors.Is(err, errToolCall) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want a rejected tool call (%s)", c.fixture, err, c.want)
		}
		if d := time.Since(start); d > 10*time.Second {
			t.Errorf("%s: the CLI ran on for %v after the tool call", c.fixture, d)
		}
	}
}

func TestCLIProviderErrors(t *testing.T) {
	for _, c := range []struct {
		provider, fixture string
		code              int
		want              string
	}{
		{"claude-code", "claude-error.jsonl", 0, "error_max_structured_output_retries"},
		{"codex", "codex-failed.jsonl", 0, "usage limit reached"},
		{"claude-code", "claude-ok.jsonl", 1, "first error line"},
		{"codex", "codex-ok.jsonl", 1, "first error line"},
	} {
		fakeCLI(t, cliExes[c.provider], c.fixture, c.code, "")
		_, err := Complete(context.Background(), cliProviderFor(t, c.provider, "m"), testRequest())
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "second error line") {
			t.Errorf("%s %s exit %d: error %v, want %q", c.provider, c.fixture, c.code, err, c.want)
		}
	}
}

// The AI time limit stops the CLI instead of waiting for it.
func TestCLIProviderTimeout(t *testing.T) {
	fakeCLI(t, "claude", "claude-ok.jsonl", 0, "exec sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := cliProviderFor(t, "claude-code", "m").Complete(ctx, testRequest())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error %v, want the deadline", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the CLI ran on for %v after the deadline", d)
	}
}

func TestCLIProviderNotOnPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := NewProvider(&config.AISettings{Provider: "codex"}); err == nil || !strings.Contains(err.Error(), "codex is not on PATH") {
		t.Errorf("error %v", err)
	}
}

// Without a model the cache keys the CLI's default by the CLI's version;
// with one, the model in the request is enough (spec §8.6).
func TestCLIProviderCacheScope(t *testing.T) {
	fakeCLI(t, "claude", "claude-ok.jsonl", 0, "")
	for model, want := range map[string]string{"": "default 9.9.9 (Fake)", "m": ""} {
		got, err := cliProviderFor(t, "claude-code", model).(*cliProvider).cacheScope(context.Background())
		if err != nil || got != want {
			t.Errorf("model %q: scope %q, %v; want %q", model, got, err, want)
		}
	}
}

// answerProvider answers every request with an empty, valid answer from
// the given model.
type answerProvider struct{ model string }

func (p answerProvider) Complete(context.Context, Request) (Response, error) {
	return Response{JSON: []byte(`{"detections":[],"unknown":[]}`), Model: p.model}, nil
}

// The result names the model the provider reports, else the configured
// one, else the CLI's default (spec §8.6).
func TestIdentifyReportsModel(t *testing.T) {
	sel := &Selected{Items: []EvidenceItem{{ID: "e1", In: "header.name", Text: "x-acme"}}}
	for _, c := range []struct{ configured, reported, want string }{
		{"", "claude-haiku-5-5", "claude-haiku-5-5"},
		{"m", "", "m"},
		{"", "", "default"},
	} {
		a := &Judge{settings: &config.AISettings{Model: c.configured}, provider: answerProvider{c.reported}, categorySet: map[string]bool{}}
		_, _, info, err := a.identify(context.Background(), nil, sel)
		if err != nil || info.Model != c.want {
			t.Errorf("configured %q, reported %q: model %q, %v; want %q", c.configured, c.reported, info.Model, err, c.want)
		}
	}
}
