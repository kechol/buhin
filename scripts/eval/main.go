// SPDX-License-Identifier: GPL-3.0-only

// Command eval measures precision and recall of `buhin --json` results
// against ground truth (spec §11.4).
//
//	go run ./scripts/eval -truth truth.jsonl results.jsonl
//
// Ground truth is JSON Lines, one target per line:
//
//	{"target": "https://www.example.com/", "present": ["wordpress", "php"], "ignore": ["jquery"]}
//
// present lists the technologies the target uses. ignore lists those the
// truth cannot settle (no tool lineage agreed either way); detecting them
// counts neither for nor against. A detection outside both is a false
// positive.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/kechol/buhin/internal/collect"
	"github.com/kechol/buhin/internal/config"
	"github.com/kechol/buhin/internal/evidence"
)

type truth struct {
	Target  string   `json:"target"`
	Present []string `json:"present"`
	Ignore  []string `json:"ignore"`
}

type result struct {
	Input        string `json:"input"`
	Target       string `json:"target"`
	Status       string `json:"status"`
	Technologies []struct {
		ID         *string `json:"id"`
		Name       string  `json:"name"`
		Confidence float64 `json:"confidence"`
	} `json:"technologies"`
}

// Band is a confidence threshold of spec §7.2.
type Band struct {
	Name string  `json:"name"`
	Min  float64 `json:"min"`
}

var bands = []Band{{"confirmed", config.BandConfirmed}, {"likely", config.BandLikely}, {"possible", config.BandPossible}}

// Score is the evaluation at one band.
type Score struct {
	Band           Band     `json:"band"`
	TP             int      `json:"tp"`
	FP             int      `json:"fp"`
	FN             int      `json:"fn"`
	Precision      float64  `json:"precision"`
	Recall         float64  `json:"recall"`
	FalsePositives []string `json:"false_positives"`
	Missed         []string `json:"missed"`
}

// Report is the whole evaluation.
type Report struct {
	Targets  int      `json:"targets"`
	Missing  []string `json:"missing"`
	NotOK    []string `json:"not_ok"`
	Scores   []Score  `json:"scores"`
	Warnings []string `json:"warnings"`
}

func main() {
	truthFile := flag.String("truth", "", "ground truth (JSON Lines)")
	asJSON := flag.Bool("json", false, "write the report as JSON")
	flag.Parse()
	if *truthFile == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: eval -truth truth.jsonl results.jsonl...")
		os.Exit(2)
	}
	truths, err := readJSONL[truth](*truthFile)
	if err != nil {
		fail(err)
	}
	var results []result
	for _, f := range flag.Args() {
		r, err := readJSONL[result](f)
		if err != nil {
			fail(err)
		}
		results = append(results, r...)
	}
	rep := Evaluate(truths, results)
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		err = enc.Encode(rep)
	} else {
		err = rep.WriteText(os.Stdout)
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "eval:", err)
	os.Exit(1)
}

func readJSONL[T any](path string) ([]T, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []T
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for line := 1; sc.Scan(); line++ {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var v T
		if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		out = append(out, v)
	}
	return out, sc.Err()
}

func key(target string) string {
	if n, err := collect.NormalizeTarget(target); err == nil {
		return n
	}
	return target
}

// Evaluate scores results against the truth at each band.
func Evaluate(truths []truth, results []result) *Report {
	rep := &Report{Targets: len(truths), Missing: []string{}, NotOK: []string{}, Warnings: []string{}}
	byTarget := map[string]result{}
	for _, r := range results {
		k := key(r.Target)
		if _, dup := byTarget[k]; dup {
			rep.Warnings = append(rep.Warnings, "several results for "+k+"; the last one is used")
		}
		byTarget[k] = r
		if r.Status != evidence.StatusOK {
			rep.NotOK = append(rep.NotOK, k+" ("+r.Status+")")
		}
	}
	for _, t := range truths {
		if _, ok := byTarget[key(t.Target)]; !ok {
			rep.Missing = append(rep.Missing, key(t.Target))
		}
	}
	for _, b := range bands {
		s := Score{Band: b, FalsePositives: []string{}, Missed: []string{}}
		for _, t := range truths {
			k := key(t.Target)
			r := byTarget[k]
			var detected []string
			for _, tech := range r.Technologies {
				if tech.Confidence >= b.Min && tech.ID != nil {
					detected = append(detected, *tech.ID)
				}
			}
			for _, id := range detected {
				switch {
				case slices.Contains(t.Present, id):
					s.TP++
				case slices.Contains(t.Ignore, id):
				default:
					s.FP++
					s.FalsePositives = append(s.FalsePositives, k+" "+id)
				}
			}
			for _, id := range t.Present {
				if !slices.Contains(detected, id) {
					s.FN++
					s.Missed = append(s.Missed, k+" "+id)
				}
			}
		}
		s.Precision = ratio(s.TP, s.TP+s.FP)
		s.Recall = ratio(s.TP, s.TP+s.FN)
		rep.Scores = append(rep.Scores, s)
	}
	return rep
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

// WriteText writes the report for people.
func (rep *Report) WriteText(w io.Writer) error {
	var errs []error
	p := func(format string, args ...any) {
		_, err := fmt.Fprintf(w, format, args...)
		errs = append(errs, err)
	}
	p("targets: %d (missing results: %d, not ok: %d)\n\n", rep.Targets, len(rep.Missing), len(rep.NotOK))
	p("%-15s %6s %6s %6s %10s %8s\n", "band", "TP", "FP", "FN", "precision", "recall")
	for _, s := range rep.Scores {
		p("%-15s %6d %6d %6d %10.3f %8.3f\n", fmt.Sprintf("%s>=%.1f", s.Band.Name, s.Band.Min), s.TP, s.FP, s.FN, s.Precision, s.Recall)
	}
	if fps := rep.Scores[0].FalsePositives; len(fps) > 0 {
		p("\nfalse positives at %s:\n", rep.Scores[0].Band.Name)
		for _, fp := range fps {
			p("  %s\n", fp)
		}
	}
	for _, list := range []struct {
		title string
		items []string
	}{{"missing results", rep.Missing}, {"not ok", rep.NotOK}, {"warnings", rep.Warnings}} {
		if len(list.items) > 0 {
			p("\n%s:\n  %s\n", list.title, strings.Join(list.items, "\n  "))
		}
	}
	return errors.Join(errs...)
}
