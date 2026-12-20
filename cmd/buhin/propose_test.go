// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// proposingLLM identifies the chat widget and answers rule requests with
// the given proposal.
func proposingLLM(t *testing.T, proposal string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &req)
		answer := proposal
		if !strings.Contains(req.Messages[0].Content, "You write detection rules") {
			m := widgetLine.FindStringSubmatch(req.Messages[1].Content)
			if m == nil {
				t.Errorf("widget not in the prompt: %s", body)
				return
			}
			answer = fmt.Sprintf(`{"detections":[{"name":"ExampleChat","category":"live-chat","version":null,"certainty":"medium","evidence_ids":[%q],"reasoning":"loader"}],"unknown":[]}`, m[1])
		} else if !strings.Contains(req.Messages[1].Content, "widget.chat.example") {
			t.Errorf("rule request lacks the cited evidence: %s", body)
		}
		content, _ := json.Marshal(answer)
		fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":%s},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`, content)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRulesPropose(t *testing.T) {
	good := `{"id":"examplechat","name":"ExampleChat","categories":["live-chat"],"signals":[{"in":"html.script.src","name":null,"path":null,"operator":"contains","value":"widget.chat.example/v2/","version":null}]}`
	aiConfig(t, proposingLLM(t, good))
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	code, out, stderr := runCLI(t, "", "rules", "propose", chatBundle(t))
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	path := filepath.Join(proposedDir(), "examplechat.yaml")
	if !strings.Contains(out, "proposed ExampleChat: "+path) {
		t.Fatalf("output %q", out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Proposed by AI for ExampleChat from the bundle ", "\n#   e1 | html.script.src | https://widget.chat.example/v2/loader.js\n", "# Checks passed: schema, RE2, matches the bundle, no unrelated bundles to check, literal length.\n", "id: examplechat", "origin: ai-proposed", "contains: 'widget.chat.example/v2/'"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("rule lacks %q:\n%s", want, data)
		}
	}
	if code, _, stderr := runCLI(t, "", "rules", "check", "--no-fix", path); code != exitOK {
		t.Errorf("the saved rule fails rules check: %s", stderr)
	}
	// A proposal is not used until it is approved.
	_, scan, _ := runCLI(t, "", "scan", chatBundle(t), "--json")
	if strings.Contains(scan, "ExampleChat") {
		t.Error("an unapproved proposal judged a scan")
	}
}

func TestRulesProposeRejects(t *testing.T) {
	short := `{"id":"examplechat","name":"ExampleChat","categories":["live-chat"],"signals":[{"in":"html.script.src","name":null,"path":null,"operator":"contains","value":"/v2/","version":null}]}`
	aiConfig(t, proposingLLM(t, short))
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	code, out, stderr := runCLI(t, "", "rules", "propose", chatBundle(t))
	if code != exitOK || !strings.Contains(out, "rejected ExampleChat: ") || !strings.Contains(out, "shorter than 6") {
		t.Fatalf("exit %d: %s%s", code, out, stderr)
	}
	if _, err := os.Stat(filepath.Join(proposedDir(), "examplechat.yaml")); err == nil {
		t.Error("a rejected proposal was saved")
	}
}

func TestRulesProposeNeedsAI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if code, _, stderr := runCLI(t, "", "rules", "propose", chatBundle(t)); code != exitUsage || !strings.Contains(stderr, "AI is not configured") {
		t.Errorf("exit %d: %s", code, stderr)
	}
}
