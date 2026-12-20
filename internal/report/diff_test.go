// SPDX-License-Identifier: GPL-3.0-only

package report

import (
	"bytes"
	"testing"
)

func tech(id, name, version string, confidence float64) Technology {
	t := Technology{Name: name, Confidence: confidence}
	if id != "" {
		t.ID = &id
	}
	if version != "" {
		t.Version = &version
	}
	return t
}

func TestCompare(t *testing.T) {
	old := &Result{Technologies: []Technology{
		tech("react", "React", "18.2.0", 0.95),
		tech("jquery", "jQuery", "3.6.0", 0.9),
		tech("nginx", "Nginx", "", 0.8),
		tech("", "ExampleChat", "", 0.45),
		tech("php", "PHP", "", 0.7),
	}}
	cur := &Result{Technologies: []Technology{
		tech("react", "React", "18.3.1", 0.95),
		tech("nginx", "Nginx", "", 0.99),
		tech("", "ExampleChat", "", 0.6),
		tech("next-js", "Next.js", "14.2.5", 0.97),
		tech("php", "PHP", "8.3", 0.7),
	}}
	var b bytes.Buffer
	d := Compare(old, cur)
	if err := WriteDiffText(&b, d); err != nil {
		t.Fatal(err)
	}
	want := "+ Next.js 14.2.5\n- jQuery 3.6.0\n~ PHP (none) -> 8.3\n~ React 18.2.0 -> 18.3.1\n"
	if b.String() != want {
		t.Errorf("text:\n%s\nwant\n%s", b.String(), want)
	}
	if Compare(old, old).Empty() != true || d.Empty() {
		t.Error("Empty")
	}
	b.Reset()
	if err := WriteDiffJSON(&b, Compare(old, old)); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != `{"schema":"buhin-diff/v1","added":[],"removed":[],"changed":[]}`+"\n" {
		t.Errorf("empty JSON: %s", got)
	}
}
