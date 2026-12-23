// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/kechol/buhin/internal/config"
)

// cliProvider runs a coding agent's CLI as a subprocess, with no tools and
// without the user's settings for it, in an empty directory (spec §8.6).
type cliProvider struct {
	exe   string
	path  string
	model string
	// args returns the arguments and standard input for req; tmp is a
	// directory for files the CLI reads, apart from its working directory.
	args func(req Request, model, tmp string) ([]string, string, error)
	// parse reads the answer from the CLI's JSON events, one per line.
	parse func(events []json.RawMessage) (Response, error)
}

// cliVersionTimeout bounds `--version`, which prints and exits.
const cliVersionTimeout = 10 * time.Second

// cliExes names the executable of each CLI provider.
var cliExes = map[string]string{"claude-code": "claude", "codex": "codex"}

func newCLI(s *config.AISettings) (*cliProvider, error) {
	path, err := CLIPath(s.Provider)
	if err != nil {
		return nil, err
	}
	p := &cliProvider{exe: cliExes[s.Provider], path: path, model: s.Model}
	if s.Provider == "claude-code" {
		p.args, p.parse = claudeArgs, parseClaude
	} else {
		p.args, p.parse = codexArgs, parseCodex
	}
	return p, nil
}

// CLIPath finds the executable of a CLI provider on PATH.
func CLIPath(provider string) (string, error) {
	exe, ok := cliExes[provider]
	if !ok {
		return "", fmt.Errorf("%q is not a CLI provider", provider)
	}
	path, err := exec.LookPath(exe)
	if err != nil {
		return "", fmt.Errorf("%s is not on PATH", exe)
	}
	return path, nil
}

// CLIVersion is the first line the CLI at path prints for --version.
func CLIVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, cliVersionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return "", fmt.Errorf("%s --version: %w", filepath.Base(path), err)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return line, nil
}

// cacheScope keys the cache: without a model the CLI's default answers,
// which its version fixes since the user's settings are not read.
func (p *cliProvider) cacheScope(ctx context.Context) (string, error) {
	if p.model != "" {
		return "", nil
	}
	v, err := CLIVersion(ctx, p.path)
	if err != nil {
		return "", err
	}
	return defaultModel + " " + v, nil
}

func (p *cliProvider) Complete(ctx context.Context, req Request) (Response, error) {
	tmp, err := os.MkdirTemp("", "buhin-ai-")
	if err != nil {
		return Response{}, err
	}
	defer os.RemoveAll(tmp)
	work := filepath.Join(tmp, "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		return Response{}, err
	}
	args, stdin, err := p.args(req, p.model, tmp)
	if err != nil {
		return Response{}, err
	}
	cmd := exec.CommandContext(ctx, p.path, args...)
	cmd.Dir = work
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Response{}, fmt.Errorf("%s: %w", p.exe, ctx.Err())
		}
		return Response{}, fmt.Errorf("%s: %v: %s", p.exe, err, firstLine(stderr.String()))
	}
	var events []json.RawMessage
	sc := bufio.NewScanner(&stdout)
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		events = append(events, json.RawMessage(bytes.Clone(line)))
	}
	if err := sc.Err(); err != nil {
		return Response{}, fmt.Errorf("%s: %w", p.exe, err)
	}
	r, err := p.parse(events)
	if err != nil {
		return Response{}, fmt.Errorf("%s: %w", p.exe, err)
	}
	return r, nil
}

// firstLine shortens the CLI's standard error for an error message.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if len(line) > 200 {
		line = line[:200]
	}
	if line == "" {
		return "no message"
	}
	return line
}

// errToolCall is an answer whose events show the model using a tool,
// which spec §8.5 never allows, whatever the answer says.
var errToolCall = errors.New("the model called a tool")

// compactSchema puts the schema on one line for a command-line argument.
func compactSchema(raw json.RawMessage) (string, error) {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return "", fmt.Errorf("request schema: %w", err)
	}
	return b.String(), nil
}
