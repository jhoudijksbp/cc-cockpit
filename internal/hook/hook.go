// Package hook installs and removes the SessionStart hook that gives each
// Claude session in a container the context of its context unit. The hook is
// one shell command in claude-docker's settings file (~/.claude/settings.docker.json):
// it asks `cockpit web` for GET /session/context and prints the answer, which
// Claude Code adds to the session's context. It never fails a start.
package hook

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Marker is in the command of the hook this package adds, so it can be found again.
const Marker = "cc-cockpit-unit-context"

// Timeout is the hook's time limit in seconds; curl gives up after 3.
const Timeout = 5

var urlRe = regexp.MustCompile(`^http://[A-Za-z0-9.-]+:[0-9]{1,5}$`)

// ErrNoSettings: the settings file does not exist. claude-docker uses it only
// when it exists, so it is never created here.
var ErrNoSettings = errors.New("the settings file does not exist")

// Command is the hook's shell command for the server at url
// (http://host.docker.internal:<port>).
func Command(url string) (string, error) {
	if !urlRe.MatchString(url) {
		return "", fmt.Errorf("the URL must look like http://host:port, not %q", url)
	}
	return ": " + Marker + "; " +
		`i=$(cat); id=$(printf '%s' "$i" | sed -n 's/.*"session_id" *: *"\([A-Za-z0-9-]*\)".*/\1/p' | head -n 1); ` +
		`[ -n "$id" ] || id=${CLAUDE_CODE_SESSION_ID:-}; ` +
		`[ -n "$id" ] && command -v curl >/dev/null 2>&1 && curl -fsS --max-time 3 -G '` + url + `/session/context' ` +
		`--data-urlencode "id=$id" --data-urlencode "cwd=${CLAUDE_PROJECT_DIR:-$PWD}" --data-urlencode format=text 2>/dev/null; exit 0`, nil
}

// Entry is the SessionStart entry for the server at url.
func Entry(url string) (*Object, error) {
	cmd, err := Command(url)
	if err != nil {
		return nil, err
	}
	h := &Object{}
	h.Set("type", "command")
	h.Set("command", cmd)
	h.Set("timeout", json.Number(strconv.Itoa(Timeout)))
	e := &Object{}
	e.Set("hooks", []any{h})
	return e, nil
}

// Install adds the hook to the settings file (replacing an older one of
// ours), after a dated backup. changed is false when it was there already.
func Install(path, url string, now time.Time) (changed bool, backup string, err error) {
	entry, err := Entry(url)
	if err != nil {
		return false, "", err
	}
	root, raw, orig, err := load(path)
	if err != nil {
		return false, "", err
	}
	hooks, err := child(root, "hooks", true)
	if err != nil {
		return false, "", err
	}
	starts, _ := hooks.Get("SessionStart")
	list, ok := starts.([]any)
	if starts != nil && !ok {
		return false, "", errors.New(`"hooks"."SessionStart" in the settings file is not a list`)
	}
	hooks.Set("SessionStart", append(without(list), entry))
	out := encode(root)
	if bytes.Equal(out, orig) {
		return false, "", nil
	}
	backup = path + ".cc-cockpit-backup-" + now.Format("20060102150405")
	if err := os.WriteFile(backup, raw, 0o600); err != nil {
		return false, "", err
	}
	return true, backup, write(path, out)
}

// Uninstall removes the hook from the settings file; changed is false when it
// was not there (or the file does not exist).
func Uninstall(path string) (changed bool, err error) {
	root, _, orig, err := load(path)
	if errors.Is(err, ErrNoSettings) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	hooks, err := child(root, "hooks", false)
	if err != nil || hooks == nil {
		return false, err
	}
	starts, _ := hooks.Get("SessionStart")
	list, ok := starts.([]any)
	if !ok {
		return false, nil
	}
	if kept := without(list); len(kept) > 0 {
		hooks.Set("SessionStart", kept)
	} else {
		hooks.Delete("SessionStart")
	}
	if len(hooks.Keys) == 0 {
		root.Delete("hooks")
	}
	out := encode(root)
	if bytes.Equal(out, orig) {
		return false, nil
	}
	return true, write(path, out)
}

// without is the SessionStart list without our hook: other hooks in the
// same entry stay, an entry left empty goes.
func without(list []any) []any {
	out := []any{}
	for _, it := range list {
		e, ok := it.(*Object)
		if !ok {
			out = append(out, it)
			continue
		}
		hs, _ := e.Get("hooks")
		l, ok := hs.([]any)
		if !ok {
			out = append(out, it)
			continue
		}
		var kept []any
		for _, h := range l {
			if o, ok := h.(*Object); ok {
				if c, _ := o.Get("command"); strings.Contains(fmt.Sprint(c), Marker) {
					continue
				}
			}
			kept = append(kept, h)
		}
		if len(kept) == len(l) {
			out = append(out, it)
		} else if len(kept) > 0 {
			e.Set("hooks", kept)
			out = append(out, e)
		}
	}
	return out
}

func child(o *Object, key string, create bool) (*Object, error) {
	v, ok := o.Get(key)
	if !ok {
		if !create {
			return nil, nil
		}
		c := &Object{}
		o.Set(key, c)
		return c, nil
	}
	c, ok := v.(*Object)
	if !ok {
		return nil, fmt.Errorf("%q in the settings file is not an object", key)
	}
	return c, nil
}

// load reads the settings file: its value, its bytes, and the value in our
// layout (what encode writes when nothing changed), so a file in another
// layout is rewritten only on a real change.
func load(path string) (root *Object, raw, norm []byte, err error) {
	raw, err = os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, ErrNoSettings
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return &Object{}, raw, encode(&Object{}), nil
	}
	v, err := decode(raw)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("the settings file is not valid JSON: %w", err)
	}
	root, ok := v.(*Object)
	if !ok {
		return nil, nil, nil, errors.New("the settings file is not a JSON object")
	}
	return root, raw, encode(root), nil
}

func write(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(name, mode)
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		_ = os.Remove(name)
	}
	return err
}

// --- JSON with the key order kept

// Object is a JSON object that keeps its key order.
type Object struct {
	Keys []string
	Vals map[string]any
}

func (o *Object) Get(k string) (any, bool) {
	v, ok := o.Vals[k]
	return v, ok
}

func (o *Object) Set(k string, v any) {
	if o.Vals == nil {
		o.Vals = map[string]any{}
	}
	if _, ok := o.Vals[k]; !ok {
		o.Keys = append(o.Keys, k)
	}
	o.Vals[k] = v
}

func (o *Object) Delete(k string) {
	if _, ok := o.Vals[k]; !ok {
		return
	}
	delete(o.Vals, k)
	for i, x := range o.Keys {
		if x == k {
			o.Keys = append(o.Keys[:i:i], o.Keys[i+1:]...)
			break
		}
	}
}

func decode(b []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	v, err := value(d)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("text after the JSON value")
	}
	return v, nil
}

func value(d *json.Decoder) (any, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch x := t.(type) {
	case json.Delim:
		switch x {
		case '{':
			o := &Object{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return nil, err
				}
				v, err := value(d)
				if err != nil {
					return nil, err
				}
				o.Set(k.(string), v)
			}
			_, err := d.Token()
			return o, err
		case '[':
			l := []any{}
			for d.More() {
				v, err := value(d)
				if err != nil {
					return nil, err
				}
				l = append(l, v)
			}
			_, err := d.Token()
			return l, err
		}
		return nil, fmt.Errorf("unexpected %v", x)
	default:
		return x, nil
	}
}

// Encode is v as JSON, as the settings file gets it.
func Encode(v any) string { return string(encode(v)) }

// encode writes v with two-space indents and a final newline.
func encode(v any) []byte {
	var b bytes.Buffer
	enc(&b, v, "")
	b.WriteByte('\n')
	return b.Bytes()
}

func enc(b *bytes.Buffer, v any, ind string) {
	switch x := v.(type) {
	case *Object:
		if len(x.Keys) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, k := range x.Keys {
			b.WriteString(ind + "  ")
			str(b, k)
			b.WriteString(": ")
			enc(b, x.Vals[k], ind+"  ")
			if i < len(x.Keys)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(ind + "}")
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, it := range x {
			b.WriteString(ind + "  ")
			enc(b, it, ind+"  ")
			if i < len(x)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(ind + "]")
	case string:
		str(b, x)
	case json.Number:
		b.WriteString(x.String())
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case nil:
		b.WriteString("null")
	default:
		j, _ := json.Marshal(x)
		b.Write(j)
	}
}

func str(b *bytes.Buffer, s string) {
	var j bytes.Buffer
	e := json.NewEncoder(&j)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	b.Write(bytes.TrimRight(j.Bytes(), "\n"))
}
