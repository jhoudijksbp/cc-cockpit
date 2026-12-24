package units

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// The links of a unit are the Markdown links under the "## References" heading
// of its page. The cockpit writes only the list items there that hold a link
// and nothing else; a link in a sentence of the owner is shown, never changed.

var (
	headingRe    = regexp.MustCompile(`^ {0,3}(#{1,6})[ \t]+(.*?)[ \t]*#*[ \t]*$`)
	refFenceRe   = regexp.MustCompile("^ {0,3}(```+|~~~+)")
	commentRe    = regexp.MustCompile(`(?s)<!--.*?-->`)
	refLinkRe    = regexp.MustCompile(`\[((?:\\.|[^\[\]\\])*)\]\((?:<((?:\\.|[^<>\\])*)>|([^\s()<>]+(?:\([^\s()<>]*\)[^\s()<>]*)*))(?:[ \t]+"[^"]*")?\)`)
	listItemRe   = regexp.MustCompile(`^([ \t]*)(?:[-*+]|\d+[.)])[ \t]+`)
	mdEscapeRe   = regexp.MustCompile("([\\\\\\[\\]`<*])")
	mdUnescapeRe = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
)

// refLink is a link under References and the line it is on. own says the line
// is a list item with nothing but the link.
type refLink struct {
	Link
	line int
	own  bool
}

// blank replaces s by spaces, newlines kept, so offsets stay the same.
func blank(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] != '\n' {
			b[i] = ' '
		}
	}
	return string(b)
}

// maskCode is the body with fenced code, HTML comments and the content of code
// spans blanked, byte for byte the same length: what is left can be a link.
func maskCode(body string) string {
	lines := strings.Split(body, "\n")
	fence := ""
	for i, l := range lines {
		m := refFenceRe.FindStringSubmatch(l)
		switch {
		case fence == "" && m != nil:
			fence = m[1]
			lines[i] = blank(l)
		case fence != "":
			if m != nil && m[1][0] == fence[0] && len(m[1]) >= len(fence) {
				fence = ""
			}
			lines[i] = blank(l)
		}
	}
	lines = strings.Split(commentRe.ReplaceAllStringFunc(strings.Join(lines, "\n"), blank), "\n")
	for i, l := range lines {
		lines[i] = maskSpans(l)
	}
	return strings.Join(lines, "\n")
}

// maskSpans blanks the content of the code spans of one line.
func maskSpans(l string) string {
	run := func(i int) int {
		n := 0
		for i+n < len(l) && l[i+n] == '`' {
			n++
		}
		return n
	}
	out := []byte(l)
	for i := 0; i < len(l); {
		if l[i] == '\\' {
			i += 2
			continue
		}
		n := run(i)
		if n == 0 {
			i++
			continue
		}
		end := -1
		for j := i + n; j < len(l); {
			if k := run(j); k == n {
				end = j
				break
			} else if k > 0 {
				j += k
			} else {
				j++
			}
		}
		if end < 0 {
			i += n
			continue
		}
		for k := i; k < end+n; k++ {
			out[k] = ' '
		}
		i = end + n
	}
	return string(out)
}

// referencesSection is the range of lines under the first "References" heading
// (the heading's line, and the line after the section); ok is false without one.
func referencesSection(masked []string) (head, end int, ok bool) {
	level := 0
	for i, l := range masked {
		m := headingRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		if ok && len(m[1]) <= level {
			return head, i, true
		}
		if !ok && strings.EqualFold(m[2], "References") {
			head, level, ok = i, len(m[1]), true
		}
	}
	return head, len(masked), ok
}

func indentOf(l string) int { return len(l) - len(strings.TrimLeft(l, " \t")) }

// ownLine says whether the list item on line i stands alone: the lines after
// it do not belong to it (more text, or items under it).
func ownLine(masked []string, i, end int) bool {
	if i+1 >= end {
		return true
	}
	next := masked[i+1]
	if strings.TrimSpace(next) == "" {
		// an indented paragraph after a blank line still belongs to the item
		for j := i + 2; j < end; j++ {
			if strings.TrimSpace(masked[j]) != "" {
				return indentOf(masked[j]) <= indentOf(masked[i])
			}
		}
		return true
	}
	return listItemRe.MatchString(next) && indentOf(next) <= indentOf(masked[i])
}

// refLinks lists the links under References, in the order of the page.
func refLinks(body string) []refLink {
	text := strings.Split(body, "\n")
	masked := strings.Split(maskCode(body), "\n")
	head, end, ok := referencesSection(masked)
	if !ok {
		return nil
	}
	var out []refLink
	for i := head + 1; i < end; i++ {
		l := masked[i]
		start := len(l)
		if m := listItemRe.FindString(l); m != "" {
			start = len(m)
		}
		for _, loc := range refLinkRe.FindAllStringSubmatchIndex(l, -1) {
			if loc[0] > 0 && (l[loc[0]-1] == '!' || l[loc[0]-1] == '\\') {
				continue // an image, or an escaped bracket
			}
			t := loc[4:6]
			if t[0] < 0 {
				t = loc[6:8]
			}
			target := mdUnescapeRe.ReplaceAllString(text[i][t[0]:t[1]], "$1")
			lk, ok := linkTo(target, mdUnescapeRe.ReplaceAllString(text[i][loc[2]:loc[3]], "$1"))
			if !ok {
				continue
			}
			alone := loc[0] == start && strings.TrimSpace(text[i][loc[1]:]) == ""
			out = append(out, refLink{Link: lk, line: i, own: alone && ownLine(masked, i, end)})
		}
	}
	return out
}

// linkTo is the link to a target, with the kind (and without a label the
// label) of its address; ok is false for what the cockpit cannot open.
func linkTo(target, label string) (Link, bool) {
	l := Link{URL: target, Label: strings.Join(strings.Fields(label), " ")}
	var def string
	switch {
	case strings.HasPrefix(target, "https://"):
		l.Kind, def = linkKind(target)
	case validPath(target):
		l.Kind, def = "path", path.Base(target)
	default:
		return Link{}, false
	}
	if l.Label == "" {
		l.Label = def
	}
	return l, true
}

// pageLinks are the links of a page, each address once. A link on a line of
// its own can be changed by the cockpit, and its label wins.
func pageLinks(body string) []Link {
	out := []Link{}
	at := map[string]int{}
	for _, r := range refLinks(body) {
		l := r.Link
		l.Editable = r.own
		if i, ok := at[l.URL]; !ok {
			at[l.URL] = len(out)
			out = append(out, l)
		} else if l.Editable && !out[i].Editable {
			out[i] = l
		}
	}
	return out
}

// withFrontLinks adds the links that are still in the frontmatter (an older
// file, or one written by hand) and not yet on the page.
func withFrontLinks(onPage, front []Link) []Link {
	seen := map[string]bool{}
	for _, l := range onPage {
		seen[l.URL] = true
	}
	for _, l := range front {
		if !seen[l.URL] {
			seen[l.URL] = true
			l.Editable = true
			onPage = append(onPage, l)
		}
	}
	return onPage
}

// linkItem is the list item for a link.
func linkItem(url, label string) string {
	if strings.ContainsAny(url, "()<> \\") {
		url = "<" + strings.NewReplacer(`\`, `\\`, "<", `\<`, ">", `\>`).Replace(url) + ">"
	}
	return "- [" + mdEscapeRe.ReplaceAllString(label, `\$1`) + "](" + url + ")"
}

// addPageLink puts a link at the end of References, a new section at the end of
// the page when there is none. ok is false when the link would not read back
// (the page ends in an open code block, say).
func addPageLink(body, url, label string) (string, bool) {
	item := linkItem(url, label)
	lines := strings.Split(body, "\n")
	masked := strings.Split(maskCode(body), "\n")
	var next string
	if head, end, ok := referencesSection(masked); ok {
		last := head
		for i := head + 1; i < end; i++ {
			if strings.TrimSpace(lines[i]) != "" {
				last = i
			}
		}
		add := []string{"", item}
		if last > head && (listItemRe.MatchString(lines[last]) || indentOf(lines[last]) > 0) {
			add = []string{item}
		}
		if last+1 == len(lines) || strings.TrimSpace(lines[last+1]) != "" { // no newline at the end, or the next heading follows at once
			add = append(add, "")
		}
		out := append(append([]string{}, lines[:last+1]...), add...)
		next = strings.Join(append(out, lines[last+1:]...), "\n")
	} else if strings.TrimSpace(body) == "" {
		next = "\n## References\n\n" + item + "\n"
	} else {
		next = strings.TrimRight(body, "\n") + "\n\n## References\n\n" + item + "\n"
	}
	for _, l := range pageLinks(next) {
		if l.URL == url && l.Label == label && l.Editable {
			return next, true
		}
	}
	return body, false
}

// changePageLink renames the own lines of a link (label not nil) or removes
// them; found is false when no line holds just that link.
func changePageLink(body, url string, label *string) (next string, found bool) {
	lines := strings.Split(body, "\n")
	drop := map[int]bool{}
	for _, r := range refLinks(body) {
		if r.URL != url || !r.own {
			continue
		}
		found = true
		if label == nil {
			drop[r.line] = true
			continue
		}
		mark := listItemRe.FindString(lines[r.line])
		lines[r.line] = mark + strings.TrimPrefix(linkItem(url, *label), "- ")
	}
	out := lines[:0]
	for i, l := range lines {
		if !drop[i] {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n"), found
}

// frontLink reads one item of the old frontmatter `links`.
func frontLink(v any) (Link, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return Link{}, false
	}
	url, ok1 := m["url"].(string)
	label, ok2 := m["label"].(string)
	kind, _ := m["kind"].(string)
	if !ok1 || !ok2 || strings.ContainsAny(url, "\n\r") || (kind == "path") != strings.HasPrefix(url, "/") {
		return Link{}, false
	}
	return linkTo(url, label)
}

// moveFrontLinks moves the frontmatter `links` of a unit file to References.
// A link whose address is there already only leaves the frontmatter; an item
// that is no usable link stays where it is. It says whether the doc changed.
func moveFrontLinks(d *doc) bool {
	list, ok := d.Meta.Val("links").(*List)
	if !ok {
		return false
	}
	kept := []any{}
	body := d.Body
	for _, it := range list.Items {
		l, ok := frontLink(toGo(it))
		if !ok {
			kept = append(kept, it)
			continue
		}
		there := false
		for _, p := range pageLinks(body) {
			there = there || p.URL == l.URL
		}
		if !there {
			if body, ok = addPageLink(body, l.URL, l.Label); !ok {
				kept = append(kept, it)
			}
		}
	}
	if len(kept) > 0 && len(kept) == len(list.Items) {
		return false
	}
	if len(kept) == 0 {
		d.Meta.Delete("links")
	} else {
		d.Meta.Set("links", &List{Items: kept})
	}
	d.Body = body
	return true
}

// MigrateLinks moves the frontmatter `links` of every unit file to the
// References section of its page. It is idempotent and returns the number of
// files it changed.
func (s *Store) MigrateLinks() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Dir == "" {
		return 0, nil
	}
	list, _, err := discover(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	n := 0
	var firstErr error
	for _, de := range list {
		raw, err := os.ReadFile(de.path)
		if err != nil {
			continue
		}
		d, err := parseDoc(de.slug, string(raw))
		if err != nil || !moveFrontLinks(d) {
			continue
		}
		if cur, err := os.ReadFile(de.path); err != nil || !bytes.Equal(cur, raw) {
			continue // edited meanwhile: the next run takes it
		}
		e := newEdit(s.Dir, "", []*doc{d}, stateFile{State: newState()}, "")
		e.dirty[de.slug] = true
		if err := e.write(); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", filepath.Base(de.path), err)
			}
			continue
		}
		n++
	}
	return n, firstErr
}

// linkUnit is the unit file a link request changes, its old frontmatter links
// moved to the page first.
func (e *Edit) linkUnit(slug string) *doc {
	d := e.docs[slug]
	if moveFrontLinks(d) {
		e.dirty[slug] = true
	}
	return d
}

// setLinks stores the page of a link change. Only the body changes, unless the
// frontmatter had links to move.
func (e *Edit) setLinks(slug, body string) error {
	if e.dirty[slug] {
		e.setBody(slug, body)
		return nil
	}
	return e.setPage(slug, body)
}
