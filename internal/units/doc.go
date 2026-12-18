package units

import (
	"regexp"
	"strings"
)

// fmComment heads the frontmatter the cockpit writes. It is a YAML comment, so
// files with the old comment ("...the cockpit helper; ..."), or with none, read the same.
const fmComment = "# Written by cockpit web; edit the body below, not this block.\n"

// frontRe is the helper's FM_RE: "---\n", the frontmatter up to the first
// "\n---", an optional newline, the body.
var frontRe = regexp.MustCompile(`(?s)^---\n(.*?)\n---\n?(.*)$`)

// doc is one unit file as the writer sees it: the frontmatter as a Map (key
// order and unknown keys kept) and the body.
type doc struct {
	Slug string
	Meta *Map
	Body string
	// Tasks are the open tasks of the body as loaded; the writer does not refresh them.
	Tasks []Task
	// Status is the unit's status as loaded ("active" when unset or unknown).
	Status string
}

// normalizeNewlines is Python's universal newlines on read.
func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// parseDoc reads a unit file like the helper's read_unit.
func parseDoc(slug, text string) (*doc, error) {
	m := frontRe.FindStringSubmatch(normalizeNewlines(text))
	if m == nil {
		return nil, errNoFrontmatter
	}
	meta, err := ParseFront(m[1])
	if err != nil {
		return nil, errInvalidYAML
	}
	if falsy(meta.Val("name")) {
		return nil, errNoName
	}
	return &doc{Slug: slug, Meta: meta, Body: m[2]}, nil
}

// dumpDoc is the helper's dump_unit.
func dumpDoc(d *doc) string {
	return "---\n" + fmComment + DumpFront(d.Meta) + "---\n" + d.Body
}
