// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

type fakeNPM map[string]error

func (f fakeNPM) Exists(_ context.Context, name string) (bool, error) {
	err, ok := f[name]
	return ok && err == nil, err
}

func TestValidate(t *testing.T) {
	sel := &Selected{
		Sources:   map[string][]string{"e4": {"e4", "e5"}, "e3": {"e3"}, "e7.1": {"e7"}, "e7.2": {"e7"}},
		Fragments: map[string]bool{"e7.1": true, "e7.2": true},
	}
	answer := `{"detections":[
 {"name":"ExampleChat","category":"live-chat","version":"3.1.0","certainty":"high","evidence_ids":["e4"],"reasoning":"loader"},
 {"name":"examplechat","category":"live-chat","version":null,"certainty":"low","evidence_ids":["e3"],"reasoning":"same vendor"},
 {"name":"Ghost","category":"live-chat","version":null,"certainty":"high","evidence_ids":["e99"],"reasoning":"made up"},
 {"name":"Nothing","category":"live-chat","version":null,"certainty":"high","evidence_ids":[],"reasoning":"no evidence"},
 {"name":"Wrong","category":"no-such-category","version":null,"certainty":"high","evidence_ids":["e3"],"reasoning":"bad category"},
 {"name":"left-pad","category":"javascript-libraries","version":"1.3.0","certainty":"medium","evidence_ids":["e7.1"],"reasoning":"license"},
 {"name":"Invented Lib","category":"javascript-libraries","version":null,"certainty":"medium","evidence_ids":["e7.2"],"reasoning":"literal"},
 {"name":"Offline Lib","category":"javascript-libraries","version":null,"certainty":"medium","evidence_ids":["e7.1"],"reasoning":"literal"},
 {"name":"React","category":"javascript-frameworks","version":null,"certainty":"medium","evidence_ids":["e3","e7.2"],"reasoning":"also"}
],"unknown":["e5"]}`
	cats := map[string]bool{"live-chat": true, "javascript-libraries": true, "javascript-frameworks": true}
	npm := fakeNPM{"left-pad": nil, "offline-lib": errors.New("timeout")}
	claims, discarded, err := Validate(context.Background(), json.RawMessage(answer), sel, cats, []Known{{ID: "react", Name: "React"}}, npm)
	if err != nil {
		t.Fatal(err)
	}
	if discarded != 5 {
		t.Errorf("discarded %d, want 5 (unsent ID, no evidence, unknown category, package not on npm, npm lookup failed)", discarded)
	}
	var names []string
	for _, c := range claims {
		names = append(names, c.Name)
	}
	if !slices.Equal(names, []string{"ExampleChat", "left-pad", "React"}) {
		t.Fatalf("claims %v", names)
	}
	chat := claims[0]
	if chat.Confidence != 0.6 || chat.Version != "3" || !slices.Equal(chat.Evidence, []string{"e4", "e5", "e3"}) {
		t.Errorf("ExampleChat %+v", chat)
	}
	if claims[1].Confidence != 0.45 || claims[1].Version != "1" {
		t.Errorf("left-pad %+v", claims[1])
	}
	if claims[2].Existing != "react" || !slices.Equal(claims[2].Evidence, []string{"e3", "e7"}) {
		t.Errorf("React %+v", claims[2])
	}
}

// unaskedNPM fails the test when the registry is asked.
type unaskedNPM struct{ t *testing.T }

func (u unaskedNPM) Exists(_ context.Context, name string) (bool, error) {
	u.t.Errorf("npm asked for %q", name)
	return true, nil
}

func TestValidateEmptyPackageName(t *testing.T) {
	sel := &Selected{Sources: map[string][]string{"e7.1": {"e7"}}, Fragments: map[string]bool{"e7.1": true}}
	answer := `{"detections":[{"name":"日本語","category":"javascript-libraries","version":null,"certainty":"medium","evidence_ids":["e7.1"],"reasoning":"literal"}],"unknown":[]}`
	claims, discarded, err := Validate(context.Background(), json.RawMessage(answer), sel, map[string]bool{"javascript-libraries": true}, nil, unaskedNPM{t})
	if err != nil || len(claims) != 0 || discarded != 1 {
		t.Errorf("claims %v, discarded %d, error %v", claims, discarded, err)
	}
}

func TestValidateRejectsMalformed(t *testing.T) {
	if _, _, err := Validate(context.Background(), json.RawMessage(`not json`), &Selected{}, nil, nil, fakeNPM{}); !errors.Is(err, ErrSchema) {
		t.Errorf("error %v", err)
	}
}

func TestNPMRegistry(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		switch r.URL.Path {
		case "/left-pad", "/@scope/pkg":
		case "/broken":
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	r := &NPMRegistry{BaseURL: srv.URL, Client: srv.Client()}
	for name, want := range map[string]bool{"left-pad": true, "@scope/pkg": true, "nope": false} {
		if got, err := r.Exists(context.Background(), name); err != nil || got != want {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	if _, err := r.Exists(context.Background(), "broken"); err == nil {
		t.Error("a server error counted as an answer")
	}
	if !slices.Contains(paths, "/@scope%2Fpkg") {
		t.Errorf("scoped name not escaped: %v", paths)
	}
}

func TestBuildRequest(t *testing.T) {
	sel := &Selected{Items: []EvidenceItem{{ID: "e1", In: "http.header", Text: "x-a: b"}}}
	r := BuildRequest("m", sel, []string{"Next.js", "React"}, []string{"cdn", "live-chat"})
	if !strings.Contains(r.System, "Already detected: Next.js, React") || !strings.Contains(r.Task, "Categories: cdn, live-chat") {
		t.Errorf("request %+v", r)
	}
	if _, err := compileSchema(r.Schema); err != nil {
		t.Fatal(err)
	}
	if PromptTokens(nil, []string{"cdn"}) < EstimateTokens(systemPrompt) {
		t.Error("prompt estimate too small")
	}
	if !strings.Contains(userText(r), "<evidence>\ne1 | http.header | x-a: b\n</evidence>") {
		t.Errorf("user text %q", userText(r))
	}
}
