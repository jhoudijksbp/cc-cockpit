package units

import (
	"regexp"
	"strings"
)

var (
	headingRe = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	fenceRe   = regexp.MustCompile("^\\s*(```|~~~)")
)

// Section is the text under the "## <name>" heading of a unit body (name
// compared case-insensitively), up to the next heading of level 1 or 2,
// trimmed; "" when the body has no such section. Lines in fenced code blocks
// are never headings.
func Section(body, name string) string {
	var out []string
	in, fence := false, ""
	for _, line := range strings.Split(normalizeNewlines(body), "\n") {
		if m := fenceRe.FindStringSubmatch(line); m != nil {
			if fence == "" {
				fence = m[1]
			} else if m[1] == fence {
				fence = ""
			}
		} else if fence == "" {
			if m := headingRe.FindStringSubmatch(line); m != nil && len(m[1]) <= 2 {
				if in {
					break
				}
				in = len(m[1]) == 2 && strings.EqualFold(strings.TrimSpace(m[2]), name)
				continue
			}
		}
		if in {
			out = append(out, line)
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
