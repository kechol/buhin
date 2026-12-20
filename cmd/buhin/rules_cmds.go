// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/detect"
	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/rules"
	"github.com/spf13/cobra"
)

// packURL is where `rules update` downloads the latest pack; the checksum
// is at packURL + ".sha256".
// TODO(spec§12): the release owner follows the provisional module path (D-012).
var packURL = "https://github.com/kechol/buhin/releases/latest/download/pack.json.gz"

// maxPackBytes bounds a downloaded pack.
const maxPackBytes = 64 << 20

func newRulesUpdateCmd(s *streams) *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Short: "Fetch the latest distributed pack and verify its checksum",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client := &http.Client{Timeout: 2 * time.Minute}
			gz, err := download(client, packURL)
			if err != nil {
				return err
			}
			sumFile, err := download(client, packURL+".sha256")
			if err != nil {
				return err
			}
			want, _, _ := strings.Cut(strings.TrimSpace(string(sumFile)), " ")
			got := sha256.Sum256(gz)
			if !strings.EqualFold(want, hex.EncodeToString(got[:])) {
				return fmt.Errorf("pack checksum mismatch: published %s, downloaded %x", want, got)
			}
			p, err := rules.DecodePack(gz)
			if err != nil {
				return err
			}
			if err := writeAtomic(packPath(), gz); err != nil {
				return err
			}
			fmt.Fprintf(s.out, "installed rule pack %s (built %s, %d rules) to %s\n", p.Version, p.Built, len(p.Rules), packPath())
			return nil
		},
	}
}

func download(client *http.Client, url string) ([]byte, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPackBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPackBytes {
		return nil, fmt.Errorf("%s: larger than %d bytes", url, maxPackBytes)
	}
	return data, nil
}

// writeAtomic replaces path so a reader never sees a partial pack.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pack-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func newRulesCheckCmd(s *streams) *cobra.Command {
	var noFix bool
	cmd := &cobra.Command{
		Use:   "check [path...]",
		Short: "Format rules, check schemas and regular expressions, and run tests",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				args = []string{config.UserRulesDir()}
			}
			files, err := ruleFiles(args)
			if err != nil {
				return err
			}
			c := &checker{noFix: noFix, out: s.out, errOut: s.err}
			return c.run(files)
		},
	}
	cmd.Flags().BoolVar(&noFix, "no-fix", false, "do not rewrite files; fail when one is not in canonical form")
	return cmd
}

// ruleFiles expands directories to their *.yaml files; the default user
// directory skips proposed/, which holds rules not yet approved.
func ruleFiles(args []string) ([]string, error) {
	var files []string
	for _, a := range args {
		st, err := os.Stat(a)
		if errors.Is(err, os.ErrNotExist) && a == config.UserRulesDir() {
			continue
		}
		if err != nil {
			return nil, usageError("%v", err)
		}
		if !st.IsDir() {
			files = append(files, a)
			continue
		}
		err = filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && p != a && a == config.UserRulesDir() && d.Name() == "proposed" {
				return filepath.SkipDir
			}
			if !d.IsDir() && filepath.Ext(p) == ".yaml" && d.Name() != "categories.yaml" {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

type checker struct {
	noFix       bool
	out, errOut io.Writer
	errs, warns int
}

func (c *checker) fail(file, format string, args ...any) {
	c.errs++
	fmt.Fprintf(c.errOut, "%s: error: %s\n", file, fmt.Sprintf(format, args...))
}

func (c *checker) warn(file, format string, args ...any) {
	c.warns++
	fmt.Fprintf(c.errOut, "%s: warning: %s\n", file, fmt.Sprintf(format, args...))
}

// repoRoot returns the rules directory of the repository layout
// (categories.yaml beside imported/, own/ and patches/) that holds file, or
// "" for a user rule.
func repoRoot(file string) string {
	dir := filepath.Dir(file)
	switch filepath.Base(dir) {
	case "imported", "own", "patches":
		root := filepath.Dir(dir)
		if _, err := os.Stat(filepath.Join(root, "categories.yaml")); err == nil {
			return root
		}
	}
	return ""
}

// context returns what checked rules are judged against: for files of the
// repository layout, that directory's categories, its rules before the
// distributed patches (which patches apply to) and after them (which tests
// run with); for user rules, the pack in use.
func (c *checker) context(files []string) (cats rules.Categories, base []*rules.Rule, full func([]*rules.Rule) []*rules.Rule, err error) {
	root := ""
	for _, f := range files {
		if root = repoRoot(f); root != "" {
			break
		}
	}
	if root == "" {
		p, _, _, err := loadPack()
		if err != nil {
			return nil, nil, nil, err
		}
		return p.Categories, p.Rules, func(checked []*rules.Rule) []*rules.Rule {
			all, err := rules.Overlay(p.Rules, checked)
			if err != nil {
				fmt.Fprintf(c.errOut, "warning: %v\n", err)
			}
			return all
		}, nil
	}
	if cats, err = rules.LoadCategories(filepath.Join(root, "categories.yaml")); err != nil {
		return nil, nil, nil, err
	}
	var layers [3][]*rules.Rule
	for i, sub := range []string{"imported", "own", "patches"} {
		list, err := rules.LoadDir(filepath.Join(root, sub), cats)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(c.errOut, "warning: %v\n", err)
		}
		layers[i] = list
	}
	base, _ = rules.Overlay(layers[0], layers[1])
	return cats, base, func([]*rules.Rule) []*rules.Rule {
		all, err := rules.Overlay(layers[0], layers[1], layers[2])
		if err != nil {
			fmt.Fprintf(c.errOut, "warning: %v\n", err)
		}
		return all
	}, nil
}

func (c *checker) run(files []string) error {
	type loaded struct {
		file string
		rule *rules.Rule
	}
	var list []loaded
	for _, f := range files {
		if err := c.format(f); err == nil {
			list = append(list, loaded{f, nil})
		}
	}
	cats, base, full, err := c.context(files)
	if err != nil {
		return err
	}
	var checked []*rules.Rule
	for i := range list {
		l := &list[i]
		if l.rule = c.checkFile(l.file, cats); l.rule == nil {
			continue
		}
		if l.rule.Patch != nil {
			if _, err := rules.Overlay(base, []*rules.Rule{l.rule}); err != nil {
				c.fail(l.file, "%v", err)
				continue
			}
		}
		checked = append(checked, l.rule)
	}
	rs := &ruleset{engine: detect.NewEngine(full(checked))}
	tests, failed := 0, 0
	for _, l := range list {
		if l.rule == nil {
			continue
		}
		for _, t := range l.rule.Tests {
			tests++
			if msg := runRuleTest(rs, l.file, l.rule.ID, t); msg != "" {
				failed++
				c.fail(l.file, "test %s: %s", t.Bundle, msg)
			}
		}
	}
	fmt.Fprintf(c.out, "checked %d files: %d errors, %d warnings, %d tests (%d failed)\n", len(files), c.errs, c.warns, tests, failed)
	if c.errs > 0 {
		return &exitError{code: exitPartial}
	}
	return nil
}

// format rewrites a file into canonical form, or with --no-fix reports
// that it is not. It returns an error when the file cannot be parsed.
func (c *checker) format(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		c.fail(file, "%v", err)
		return err
	}
	canon, err := rules.FormatFile(file, data)
	if err != nil {
		c.fail(file, "%v", err)
		return err
	}
	if !bytes.Equal(canon, data) {
		if c.noFix {
			c.fail(file, "not in canonical form (run buhin rules check without --no-fix)")
		} else if err := os.WriteFile(file, canon, 0o644); err != nil {
			c.fail(file, "%v", err)
		} else {
			fmt.Fprintf(c.out, "formatted %s\n", file)
		}
	}
	return nil
}

// checkFile checks a file's schema and signals. It returns the rule when
// it loaded.
func (c *checker) checkFile(file string, cats rules.Categories) *rules.Rule {
	r, err := rules.LoadFile(file, cats)
	if err != nil {
		c.fail(file, "%v", err)
		return nil
	}
	var sigs []rules.Signal
	if r.Detect != nil {
		sigs = append(slices.Clone(r.Detect.Any), r.Detect.None...)
	}
	if r.Patch != nil {
		sigs = append(sigs, r.Patch.Add...)
	}
	for _, s := range flatten(sigs) {
		m, err := detect.Compile(&s)
		if err != nil {
			c.fail(file, "signal %s: %v", s.ID, err)
			continue
		}
		if m.UsesFallback() {
			c.warn(file, "signal %s: regex %q runs on the fallback engine", s.ID, s.Regex)
		}
		if op, v, ok := rules.StringOperator(s.Regex); s.Regex != "" && ok {
			c.warn(file, "signal %s: regex %q can be %s: '%s'", s.ID, s.Regex, op, v)
		}
	}
	return r
}

func flatten(sigs []rules.Signal) []rules.Signal {
	var out []rules.Signal
	for _, s := range sigs {
		if s.IsGroup() {
			out = append(out, flatten(s.All)...)
		} else {
			out = append(out, s)
		}
	}
	return out
}

// runRuleTest judges a test bundle, resolved next to the rule file first
// and then from the working directory, and compares the expectation.
func runRuleTest(rs *ruleset, file, id string, t rules.Test) string {
	dir := filepath.Join(filepath.Dir(file), t.Bundle)
	if !evidence.IsBundle(dir) {
		dir = t.Bundle
	}
	b, err := evidence.Read(dir)
	if err != nil {
		return err.Error()
	}
	res := judgeBundle(b, rs, nil)
	var version string
	detected := false
	for _, tech := range res.Technologies {
		if tech.ID != nil && *tech.ID == id {
			detected = true
			if tech.Version != nil {
				version = *tech.Version
			}
		}
	}
	switch {
	case detected != t.Expect.Detected:
		return fmt.Sprintf("detected = %v, want %v", detected, t.Expect.Detected)
	case t.Expect.Version != "" && version != t.Expect.Version:
		return fmt.Sprintf("version = %q, want %q", version, t.Expect.Version)
	}
	return ""
}

func newRulesShowCmd(s *streams) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "Show a technology's rule definition (after patches) and its origin",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			p, source, _, err := loadPack()
			if err != nil {
				return err
			}
			var origin []string
			var base *rules.Rule
			for _, r := range p.Rules {
				if r.ID == id {
					base = r
				}
			}
			if base != nil {
				line := fmt.Sprintf("# pack %s (%s): %s", p.Version, source, base.Provenance.Origin)
				if src := base.Provenance.Source; src != nil {
					line += fmt.Sprintf(" from %s@%s", src.Repository, src.Commit)
				}
				origin = append(origin, line)
			}
			paths, _ := filepath.Glob(filepath.Join(config.UserRulesDir(), "*.yaml"))
			var user []*rules.Rule
			for _, path := range paths {
				r, err := rules.LoadFile(path, p.Categories)
				if err != nil || r.ID != id {
					continue
				}
				user = append(user, r)
				kind := "user rule (replaces the pack's)"
				if r.Patch != nil {
					kind = "user patch"
				}
				origin = append(origin, fmt.Sprintf("# %s: %s", kind, path))
			}
			var start []*rules.Rule
			if base != nil {
				start = []*rules.Rule{base}
			}
			final, err := rules.Overlay(start, user)
			if err != nil {
				origin = append(origin, fmt.Sprintf("# not applied: %v", err))
			}
			if len(final) == 0 {
				return &exitError{code: exitPartial, err: fmt.Errorf("no rule %q", id)}
			}
			data, err := rules.Format(final[0])
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(s.out, "%s\n%s", strings.Join(origin, "\n"), data)
			return err
		},
	}
}
