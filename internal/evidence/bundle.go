// SPDX-License-Identifier: GPL-3.0-only

package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/kechol/buhin/internal/config"
)

// BundleSchema identifies the bundle layout of spec §5.4.
const BundleSchema = "buhin.bundle/v1"

// Statuses of a scan (spec §9.1).
const (
	StatusOK      = "ok"
	StatusBlocked = "blocked"
	StatusError   = "error"
)

// Manifest describes how a bundle was collected (spec §5.4). Status, the
// HTTP status code and the warnings are kept so that judging the bundle again
// reproduces the original result.
type Manifest struct {
	Schema       string    `json:"schema"`
	Input        string    `json:"input"`
	Target       string    `json:"target"`
	FinalURL     string    `json:"final_url"`
	ScannedAt    time.Time `json:"scanned_at"`
	Flags        []string  `json:"flags"`
	Version      string    `json:"version"`
	Status       string    `json:"status"`
	Error        string    `json:"error,omitempty"`
	StatusCode   int       `json:"status_code,omitempty"`
	Warnings     []string  `json:"warnings"`
	HTML         string    `json:"html,omitempty"`
	RenderedHTML string    `json:"rendered_html,omitempty"`
}

// Bundle is all evidence of one target, as stored on disk.
type Bundle struct {
	Manifest     Manifest
	Evidence     []Evidence
	HTML         string
	RenderedHTML string
}

// IsBundle reports whether dir holds a bundle (contains manifest.json).
func IsBundle(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "manifest.json"))
	return err == nil && !st.IsDir()
}

// Write stores the bundle in dir. Values longer than
// config.InlineValueMaxBytes go to bodies/, named by their SHA-256. The
// bundle must already be redacted (Finalize and Redactor.Bundle); files are
// readable by the owner only because they hold fetched page content.
func Write(dir string, b *Bundle) error {
	bodies := filepath.Join(dir, "bodies")
	if err := os.MkdirAll(bodies, 0o700); err != nil {
		return err
	}
	putBody := func(content string) (string, error) {
		sum := sha256.Sum256([]byte(content))
		name := hex.EncodeToString(sum[:])
		return name, os.WriteFile(filepath.Join(bodies, name), []byte(content), 0o600)
	}
	m := b.Manifest
	m.Schema = BundleSchema
	if m.Warnings == nil {
		m.Warnings = []string{}
	}
	if m.Flags == nil {
		m.Flags = []string{}
	}
	var err error
	if b.HTML != "" {
		if m.HTML, err = putBody(b.HTML); err != nil {
			return err
		}
	}
	if b.RenderedHTML != "" {
		if m.RenderedHTML, err = putBody(b.RenderedHTML); err != nil {
			return err
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	for _, e := range b.Evidence {
		body := ""
		if len(e.Value) > config.InlineValueMaxBytes {
			if body, err = putBody(e.Value); err != nil {
				return err
			}
		}
		if err := enc.Encode(e.record(body)); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "evidence.jsonl"), buf.Bytes(), 0o600); err != nil {
		return err
	}
	mj, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), append(mj, '\n'), 0o600)
}

// Read loads a bundle written by Write.
func Read(dir string) (*Bundle, error) {
	mj, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	b := &Bundle{}
	if err := json.Unmarshal(mj, &b.Manifest); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, "manifest.json"), err)
	}
	if b.Manifest.Schema != BundleSchema {
		return nil, fmt.Errorf("%s: unsupported bundle schema %q", dir, b.Manifest.Schema)
	}
	getBody := func(name string) (string, error) {
		if name == "" {
			return "", nil
		}
		if len(name) != sha256.Size*2 || filepath.Base(name) != name {
			return "", fmt.Errorf("%s: invalid body reference %q", dir, name)
		}
		data, err := os.ReadFile(filepath.Join(dir, "bodies", name))
		return string(data), err
	}
	if b.HTML, err = getBody(b.Manifest.HTML); err != nil {
		return nil, err
	}
	if b.RenderedHTML, err = getBody(b.Manifest.RenderedHTML); err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(dir, "evidence.jsonl"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// A decoder, not a line scanner: Write inlines names, paths and URLs of
	// any length, so a record has no line length limit.
	dec := json.NewDecoder(f)
	for n := 1; ; n++ {
		var r record
		if err := dec.Decode(&r); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("%s: record %d: %w", filepath.Join(dir, "evidence.jsonl"), n, err)
		}
		e := r.evidence()
		if r.Body != "" {
			if e.Value, err = getBody(r.Body); err != nil {
				return nil, err
			}
		}
		b.Evidence = append(b.Evidence, e)
	}
	return b, nil
}
