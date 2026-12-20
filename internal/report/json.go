// SPDX-License-Identifier: GPL-3.0-only

package report

import (
	"bytes"
	"encoding/json"
	"io"
)

// WriteJSON writes the result as one line of JSON (JSONL).
func WriteJSON(w io.Writer, r *Result) error { return writeJSON(w, r) }

// WriteDiffJSON writes a difference as one line of JSON (spec §2.2).
func WriteDiffJSON(w io.Writer, d *Diff) error { return writeJSON(w, d) }

func writeJSON(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}
