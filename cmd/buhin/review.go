// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/report"
	"github.com/kechol/buhin/internal/rules"
	"github.com/spf13/cobra"
)

func newRulesReviewCmd(s *streams) *cobra.Command {
	return &cobra.Command{
		Use:   "review",
		Short: "Approve, edit or reject validated proposals one by one",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rs, err := loadRules()
			if err != nil {
				return err
			}
			r := &reviewer{in: bufio.NewReader(s.in), out: s.out, cats: rs.Categories, edit: runEditor}
			return r.run(isTerminal(s.in) && isTerminal(s.out))
		},
	}
}

type reviewer struct {
	in   *bufio.Reader
	out  io.Writer
	cats rules.Categories
	edit func(path string) error
}

// run goes through the proposals (spec §8.7). Off a terminal it only lists
// them.
func (r *reviewer) run(interactive bool) error {
	paths, err := filepath.Glob(filepath.Join(proposedDir(), "*.yaml"))
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		fmt.Fprintf(r.out, "no proposals in %s\n", proposedDir())
		return nil
	}
	for _, path := range paths {
		if !interactive {
			fmt.Fprintf(r.out, "%s\t%s\n", path, r.status(path))
			continue
		}
		if quit, err := r.review(path); err != nil || quit {
			return err
		}
	}
	return nil
}

// status is the result of loading a proposal as a user rule.
func (r *reviewer) status(path string) string {
	if _, err := rules.LoadFile(path, r.cats); err != nil {
		return report.Safe(err.Error())
	}
	return "ok"
}

// review shows one proposal and acts on the answer until the proposal is
// approved, rejected or skipped.
func (r *reviewer) review(path string) (quit bool, err error) {
	for {
		data, err := os.ReadFile(path)
		if err != nil {
			return false, err
		}
		fmt.Fprintf(r.out, "\n== %s\n%s\ncheck: %s\n[a]pprove, [e]dit, [r]eject, [s]kip, [q]uit? ", path, safeLines(string(data)), r.status(path))
		line, err := r.in.ReadString('\n')
		if err != nil && line == "" {
			fmt.Fprintln(r.out)
			return true, nil
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "a", "approve":
			dest, err := r.approve(path)
			if err != nil {
				fmt.Fprintf(r.out, "not approved: %s\n", report.Safe(err.Error()))
				continue
			}
			fmt.Fprintf(r.out, "approved: %s\n", dest)
			return false, nil
		case "e", "edit":
			if err := r.edit(path); err != nil {
				fmt.Fprintf(r.out, "editor: %s\n", report.Safe(err.Error()))
			}
		case "r", "reject":
			if err := os.Remove(path); err != nil {
				return false, err
			}
			fmt.Fprintf(r.out, "rejected: %s\n", path)
			return false, nil
		case "s", "skip", "":
			return false, nil
		case "q", "quit":
			return true, nil
		}
	}
}

// safeLines escapes a file's text for the terminal line by line, so that
// its line breaks stay.
func safeLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = report.Safe(l)
	}
	return strings.Join(lines, "\n")
}

// approve moves a proposal that loads as a user rule into the user rules,
// where the next scan uses it. An existing user rule is never replaced.
func (r *reviewer) approve(path string) (string, error) {
	if _, err := rules.LoadFile(path, r.cats); err != nil {
		return "", err
	}
	dest := filepath.Join(config.UserRulesDir(), filepath.Base(path))
	if _, err := os.Stat(dest); err == nil {
		return "", fmt.Errorf("%s exists; edit the proposal or reject it", dest)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return dest, os.Rename(path, dest)
}

// runEditor opens path in $VISUAL or $EDITOR (vi when neither is set) on
// the terminal.
func runEditor(path string) error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	args := strings.Fields(editor)
	if len(args) == 0 {
		args = []string{"vi"}
	}
	cmd := exec.Command(args[0], append(args[1:], path)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
