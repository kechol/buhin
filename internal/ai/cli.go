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
	// parser reads the CLI's JSON events of one query.
	parser func() eventParser
}

// eventParser reads a CLI's JSON events as they arrive. event fails as
// soon as an event shows a tool, so that the CLI is stopped before the
// tool runs (spec §8.5, §8.6); answer gives the answer once the CLI exits.
type eventParser interface {
	event(raw json.RawMessage) error
	answer() (Response, error)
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
		p.args, p.parser = claudeArgs, func() eventParser { return &claudeParser{} }
	} else {
		p.args, p.parser = codexArgs, func() eventParser { return &codexParser{} }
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
	run, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(run, p.path, args...)
	cmd.Dir = work
	cmd.Stdin = strings.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Response{}, err
	}
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		return Response{}, fmt.Errorf("%s: %w", p.exe, err)
	}
	defer relayInterrupts(cmd)()
	parser := p.parser()
	sc := bufio.NewScanner(stdout)
	sc.Buffer(nil, 16<<20)
	var eventErr error
	for eventErr == nil && sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) > 0 && line[0] == '{' {
			eventErr = parser.event(json.RawMessage(line))
		}
	}
	if eventErr == nil {
		eventErr = sc.Err()
	}
	if eventErr != nil {
		stop()
	}
	waitErr := cmd.Wait()
	switch {
	case eventErr != nil:
		return Response{}, fmt.Errorf("%s: %w", p.exe, eventErr)
	case ctx.Err() != nil:
		return Response{}, fmt.Errorf("%s: %w", p.exe, ctx.Err())
	case waitErr != nil:
		return Response{}, fmt.Errorf("%s: %v: %s", p.exe, waitErr, firstLine(stderr.String()))
	}
	r, err := parser.answer()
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
