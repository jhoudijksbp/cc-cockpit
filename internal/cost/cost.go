// Package cost estimates what a session's tokens would cost at list rates
// (design S4). On a subscription nothing is billed per token: the estimate
// shows how heavy a session is.
package cost

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"cc-cockpit/internal/transcript"
)

// Price in dollars per million tokens. Cache writes cost 1.25x Input (5
// minutes) and 2x Input (1 hour).
type Price struct {
	Input, Output, CacheRead float64
}

// Table maps a model ID to its price.
type Table map[string]Price

// BuiltinDate is when the built-in prices were last checked (LiteLLM's price
// catalog).
const BuiltinDate = "2026-12-23"

// Builtin are list prices of the current models.
func Builtin() Table {
	return Table{
		"claude-opus-5-6":   {Input: 4, Output: 20, CacheRead: 0.20},
		"claude-opus-5-5":   {Input: 4, Output: 20, CacheRead: 0.20},
		"claude-sonnet-5-6": {Input: 2, Output: 10, CacheRead: 0.10},
		"claude-sonnet-5-5": {Input: 2, Output: 10, CacheRead: 0.10},
		"claude-haiku-5-5":  {Input: 0.10, Output: 0.50, CacheRead: 0.01},
		"claude-fable-5-2":  {Input: 8, Output: 40, CacheRead: 0.20},
	}
}

// FileName is the prices file in cc-cockpit's configuration directory.
const FileName = "prices"

// Load returns the built-in prices with the file's lines on top:
// `model input output cache_read`, dollars per million tokens, # comments.
// A missing file is no error.
func Load(path string) (Table, error) {
	t := Builtin()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return t, nil
	}
	if err != nil {
		return t, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		n++
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 4 {
			return t, fmt.Errorf("%s line %d: want model input output cache_read", path, n)
		}
		var v [3]float64
		for i := range v {
			if v[i], err = strconv.ParseFloat(fields[i+1], 64); err != nil {
				return t, fmt.Errorf("%s line %d: %q is not a number", path, n, fields[i+1])
			}
		}
		t[fields[0]] = Price{Input: v[0], Output: v[1], CacheRead: v[2]}
	}
	return t, sc.Err()
}

// Of returns the estimated dollars for tokens per model. known is false when
// a model with tokens is not in the table; its tokens are then left out.
func (t Table) Of(usage map[string]transcript.Usage) (dollars float64, known bool) {
	known = true
	for model, u := range usage {
		p, ok := t[model]
		if !ok {
			known = false
			continue
		}
		dollars += (float64(u.Input)*p.Input +
			float64(u.Output)*p.Output +
			float64(u.CacheRead)*p.CacheRead +
			float64(u.CacheWrite5m)*p.Input*1.25 +
			float64(u.CacheWrite1h)*p.Input*2) / 1e6
	}
	return dollars, known
}

// Reload returns the estimated dollars for writing tokens of context to the
// cache again after it expired. oneHour picks the 1-hour cache's rate. known is
// false when the model is not in the table.
func (t Table) Reload(model string, tokens int64, oneHour bool) (dollars float64, known bool) {
	p, ok := t[model]
	if !ok {
		return 0, false
	}
	rate := 1.25
	if oneHour {
		rate = 2
	}
	return float64(tokens) * p.Input * rate / 1e6, true
}
