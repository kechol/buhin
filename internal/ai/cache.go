// SPDX-License-Identifier: GPL-3.0-only

package ai

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/kechol/buhin/internal/config"
)

// Cache keeps answers in ~/.cache/buhin/ai/ for config.AICacheTTL, keyed by
// everything that shapes them (spec §8.6): the model, the prompt and its
// version, and the compressed evidence. Scope names the endpoint, so that
// two providers serving the same model name keep apart.
type Cache struct {
	Dir   string
	Scope string
}

// DefaultCache is the AI response cache under the XDG cache directory.
func DefaultCache() Cache { return Cache{Dir: filepath.Join(config.CacheDir(), "ai")} }

func (c Cache) path(req Request) string {
	data, _ := json.Marshal(struct {
		Scope         string
		PromptVersion int
		Request       Request
	}{c.Scope, PromptVersion, req})
	sum := sha256.Sum256(data)
	return filepath.Join(c.Dir, hex.EncodeToString(sum[:])+".json")
}

// Get returns a stored answer that has not expired.
func (c Cache) Get(req Request) (Response, bool) {
	p := c.path(req)
	info, err := os.Stat(p)
	if err != nil || time.Since(info.ModTime()) > config.AICacheTTL {
		return Response{}, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return Response{}, false
	}
	var r Response
	if json.Unmarshal(data, &r) != nil {
		return Response{}, false
	}
	return r, true
}

// Put stores an answer; a failure only costs a later query.
func (c Cache) Put(req Request, r Response) {
	data, err := json.Marshal(r)
	if err != nil || os.MkdirAll(c.Dir, 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(c.Dir, ".tmp-*")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil || tmp.Close() != nil {
		tmp.Close()
		return
	}
	os.Rename(tmp.Name(), c.path(req))
}
