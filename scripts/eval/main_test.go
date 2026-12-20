// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func parseResults(t *testing.T, lines ...string) []result {
	t.Helper()
	var out []result
	for _, l := range lines {
		var r result
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestEvaluate(t *testing.T) {
	truths := []truth{
		{Target: "www.example.com", Present: []string{"wordpress", "php"}, Ignore: []string{"jquery"}},
		{Target: "https://shop.example.org/", Present: []string{"shopify"}},
		{Target: "https://gone.example.net/", Present: []string{"nginx"}},
	}
	results := parseResults(t,
		`{"target":"https://www.example.com/","status":"ok","technologies":[{"id":"wordpress","confidence":0.97},{"id":"php","confidence":0.7},{"id":"jquery","confidence":0.7},{"id":"drupal","confidence":0.95}]}`,
		`{"target":"https://shop.example.org/","status":"blocked","technologies":[{"id":"shopify","confidence":0.4}]}`,
	)
	rep := Evaluate(truths, results)
	confirmed, likely, possible := rep.Scores[0], rep.Scores[1], rep.Scores[2]
	if confirmed.TP != 1 || confirmed.FP != 1 || confirmed.FN != 3 || confirmed.FalsePositives[0] != "https://www.example.com/ drupal" {
		t.Errorf("confirmed %+v", confirmed)
	}
	if likely.TP != 2 || likely.FP != 1 || likely.FN != 2 || likely.Precision != 2.0/3 || likely.Recall != 0.5 {
		t.Errorf("likely %+v", likely)
	}
	if possible.TP != 3 || possible.FN != 1 {
		t.Errorf("possible %+v", possible)
	}
	if len(rep.Missing) != 1 || len(rep.NotOK) != 1 {
		t.Errorf("missing %v not ok %v", rep.Missing, rep.NotOK)
	}
	var buf bytes.Buffer
	if err := rep.WriteText(&buf); err != nil || !strings.Contains(buf.String(), "false positives at confirmed:\n  https://www.example.com/ drupal") {
		t.Errorf("text:\n%s", buf.String())
	}
}
