// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kechol/buhin/internal/evidence"
	"github.com/kechol/buhin/internal/rules"
)

func proposalJSON(signals string) json.RawMessage {
	return json.RawMessage(`{"id":"Example Chat","name":"ExampleChat","categories":["live-chat"],"signals":[` + signals + `]}`)
}

const loaderSignal = `{"in":"html.script.src","name":null,"path":null,"operator":"contains","value":"widget.chat.example/v2/loader","version":null}`

func TestProposalRule(t *testing.T) {
	r, err := ProposalRule(proposalJSON(loaderSignal + `,{"in":"http.cookie","name":"exchat_visitor","path":null,"operator":"exists","value":null,"version":null}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "example-chat" || r.Provenance.Origin != rules.OriginAIProposed || len(r.Detect.Any) != 2 {
		t.Fatalf("rule %+v", r)
	}
	if s := r.Detect.Any[1]; s.ID != "ai-2" || !s.Exists || s.Name != "exchat_visitor" {
		t.Errorf("exists signal %+v", s)
	}
	if _, err := ProposalRule(proposalJSON(`{"in":"html.meta","name":null,"path":null,"operator":"regex","value":null,"version":null}`)); err == nil {
		t.Error("a signal without a pattern passed the rule schema")
	}
}

func TestCheckProposal(t *testing.T) {
	positive := []evidence.Evidence{{ID: "e1", In: "html.script.src", Value: "https://widget.chat.example/v2/loader.js", Mode: evidence.Passive}}
	unrelated := map[string][]evidence.Evidence{"other": {{ID: "e1", In: "html.script.src", Value: "https://cdn.example/app.js", Mode: evidence.Passive}}}
	for _, c := range []struct{ signal, want string }{
		{loaderSignal, ""},
		{`{"in":"html.script.src","name":null,"path":null,"operator":"regex","value":"loader(?=\\.js)","version":null}`, "not RE2"},
		{`{"in":"html.script.src","name":null,"path":null,"operator":"contains","value":"other-vendor.example","version":null}`, "does not match the evidence"},
		{`{"in":"html.script.src","name":null,"path":null,"operator":"contains","value":".js","version":null}`, "matches the unrelated bundle other"},
		{`{"in":"html.script.src","name":null,"path":null,"operator":"contains","value":"/v2/","version":null}`, "shorter than 6"},
		{`{"in":"html.script.src","name":null,"path":null,"operator":"regex","value":"w.dget.ch.t.ex","version":null}`, "shorter than 6"},
		{`{"in":"html.script.src","name":null,"path":null,"operator":"contains","value":"widget.example","version":null}`, "does not match"},
	} {
		r, err := ProposalRule(proposalJSON(c.signal))
		if err != nil {
			t.Fatalf("%s: %v", c.signal, err)
		}
		err = CheckProposal(r, positive, unrelated)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", c.signal, err, c.want)
		}
	}
}

func TestCommonWords(t *testing.T) {
	for lit, want := range map[string]bool{"static/main": true, "powered-by-server": true, "exchat_visitor": false, "": true} {
		if got := onlyCommonWords(lit); got != want {
			t.Errorf("%q: %v", lit, got)
		}
	}
}
