package units

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// orderedJSON reads a JSON value keeping object key order; numbers become Int or float64.
func orderedJSON(t *testing.T, dec *json.Decoder) any {
	t.Helper()
	tok, err := dec.Token()
	if err != nil {
		t.Fatal(err)
	}
	switch x := tok.(type) {
	case json.Delim:
		switch x {
		case '{':
			m := NewMap()
			for dec.More() {
				k, _ := dec.Token()
				m.Set(k.(string), orderedJSON(t, dec))
			}
			dec.Token()
			return m
		case '[':
			l := &List{Items: []any{}}
			for dec.More() {
				l.Items = append(l.Items, orderedJSON(t, dec))
			}
			dec.Token()
			return l
		}
	case json.Number:
		s := x.String()
		if strings.ContainsAny(s, ".eE") {
			f, _ := x.Float64()
			return f
		}
		return Int(s)
	}
	return tok // string, bool, nil
}

func TestDumpFrontGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string          `json:"name"`
		Value  json.RawMessage `json:"value"`
		Source *string         `json:"source"`
		YAML   string          `json:"yaml"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 1000 {
		t.Fatalf("only %d golden cases", len(cases))
	}
	for _, c := range cases {
		var got string
		if c.Source != nil {
			m, err := ParseFront(*c.Source)
			if err != nil {
				t.Errorf("%s: %v", c.Name, err)
				continue
			}
			got = DumpFront(m)
		} else {
			dec := json.NewDecoder(bytes.NewReader(c.Value))
			dec.UseNumber()
			got = DumpFront(orderedJSON(t, dec).(*Map))
		}
		if got != c.YAML {
			t.Errorf("%s:\n got: %q\nwant: %q", c.Name, got, c.YAML)
		}
	}
}

func TestParseFrontErrors(t *testing.T) {
	for _, in := range []string{"a: [", "- a\n- b\n", "a: *x\n", "<<: {b: 1}\n", "a: !!int 5\n", "a: =\n"} {
		if _, err := ParseFront(in); err == nil {
			t.Errorf("%q: want an error", in)
		}
	}
}

// TestRoundTripRealUnits compares load -> dump of real unit files with what
// the Python helper writes. The files are not part of the repo: point
// COCKPIT_REAL_UNITS at a folder of them (read only) to run it.
func TestRoundTripRealUnits(t *testing.T) {
	dir := os.Getenv("COCKPIT_REAL_UNITS")
	if dir == "" {
		t.Skip("COCKPIT_REAL_UNITS is not set")
	}
	uv, err := exec.LookPath("uv")
	if err != nil {
		t.Skip("uv is not installed")
	}
	cmd := exec.Command(uv, "run", "--no-project", "--with", "pyyaml", "python", "-I", "testdata/dump_units.py", dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("python: %v\n%s", err, stderr.String())
	}
	var want map[string]string
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 {
		t.Fatal("no unit files")
	}
	for slug, w := range want {
		raw, err := os.ReadFile(filepath.Join(dir, slug+".md"))
		if err != nil {
			t.Fatal(err)
		}
		d, err := parseDoc(slug, string(raw))
		if err != nil {
			t.Errorf("%s: %v", slug, err)
			continue
		}
		if got := dumpDoc(d); got != w {
			t.Errorf("%s differs:\n got: %q\nwant: %q", slug, got, w)
		}
	}
}

var _ = io.EOF
