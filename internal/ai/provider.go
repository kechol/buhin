// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kechol/buhin/internal/config"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Provider sends one request to an LLM and returns its JSON answer
// (spec §8.6).
type Provider interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

// Request is one query. Evidence is page data and travels apart from the
// instructions in System and Task.
type Request struct {
	Model     string
	System    string
	Evidence  []EvidenceItem
	Task      string
	Schema    json.RawMessage
	MaxTokens int
}

// EvidenceItem is one line of the evidence block: `id | in | text`.
type EvidenceItem struct {
	ID   string
	In   string
	Text string
}

// Response is the provider's answer, which Complete checks against the
// request's schema. Model is the model that answered when the provider
// reports it.
type Response struct {
	JSON         json.RawMessage
	InputTokens  int
	OutputTokens int
	Model        string
}

// ErrSchema marks an answer that does not conform to the request's schema.
var ErrSchema = errors.New("response does not conform to the schema")

// NewProvider returns the adapter that s names.
func NewProvider(s *config.AISettings) (Provider, error) {
	switch s.Provider {
	case "anthropic":
		return newAnthropic(s), nil
	case "openai-compatible":
		return newOpenAI(s), nil
	case "claude-code", "codex":
		return newCLI(s)
	}
	return nil, fmt.Errorf("unknown ai.provider %q", s.Provider)
}

// Complete queries p within the AI time limit and checks the answer
// against req.Schema, asking once more when it does not conform. The
// returned token counts cover both attempts.
func Complete(ctx context.Context, p Provider, req Request) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, config.AITimeout)
	defer cancel()
	sch, err := compileSchema(req.Schema)
	if err != nil {
		return Response{}, err
	}
	var total Response
	for range 2 {
		r, err := p.Complete(ctx, req)
		if err != nil {
			return Response{}, err
		}
		total.InputTokens += r.InputTokens
		total.OutputTokens += r.OutputTokens
		total.Model = r.Model
		if err = validate(sch, r.JSON); err == nil {
			total.JSON = r.JSON
			return total, nil
		}
		total.JSON = nil
	}
	return total, ErrSchema
}

func compileSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("request schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("request.json", doc); err != nil {
		return nil, fmt.Errorf("request schema: %w", err)
	}
	return c.Compile("request.json")
}

func validate(sch *jsonschema.Schema, raw json.RawMessage) error {
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	return sch.Validate(v)
}

// userText is the user turn: the evidence as a data block, then the task.
// Values are single lines, so a value cannot open a line of its own.
func userText(req Request) string {
	var b strings.Builder
	b.WriteString("<evidence>\n")
	for _, e := range req.Evidence {
		e.Text = oneLine(e.Text)
		b.WriteString(itemLine(e))
	}
	b.WriteString("</evidence>\n\n")
	b.WriteString(req.Task)
	return b.String()
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// schemaMap decodes the schema for SDKs that take it as a map.
func schemaMap(raw json.RawMessage) (map[string]any, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("request schema: %w", err)
	}
	return m, nil
}
