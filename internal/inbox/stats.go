package inbox

import (
	"fmt"
	"regexp"
	"strings"

	"cc-cockpit/internal/session"
)

// detailIndent puts the second line under the session name: the marker (2),
// "P1 " (3), the icon and a space (2), the state word and a space (10).
const detailIndent = 2 + 3 + 2 + wordWidth + 1

// details is a row's second line: title · branch · model effort · context · cost.
func (m Model) details(s session.Session) string {
	st := s.Stats
	if st == nil {
		return ""
	}
	var parts []string
	if st.Title != "" {
		parts = append(parts, clip(st.Title, 48))
	}
	if st.Branch != "" {
		parts = append(parts, "⎇ "+clip(st.Branch, 30))
	}
	if st.Model != "" {
		parts = append(parts, strings.TrimSpace(ShortModel(st.Model)+" "+st.Effort))
	}
	if st.Context > 0 {
		parts = append(parts, Tokens(st.Context)+" ctx")
	}
	if m.Prices != nil && len(st.Usage) > 0 {
		d, known := m.Prices.Of(st.Usage)
		if known {
			parts = append(parts, Dollars(d))
		} else {
			parts = append(parts, "≈$?")
		}
	}
	return strings.Join(parts, " · ")
}

// total is the header's estimated cost of the live sessions, "" without stats.
func (m Model) total() string {
	if m.Prices == nil {
		return ""
	}
	var sum float64
	have, complete := false, true
	for _, r := range m.rows {
		if r.Stats == nil || len(r.Stats.Usage) == 0 {
			continue
		}
		d, known := m.Prices.Of(r.Stats.Usage)
		sum += d
		have = true
		complete = complete && known
	}
	if !have {
		return ""
	}
	if !complete {
		return Dollars(sum) + "+ (incomplete)"
	}
	return Dollars(sum)
}

var version = regexp.MustCompile(`-(\d+)-(\d+)$`)

// ShortModel turns claude-opus-5-5 into opus-5.5.
func ShortModel(id string) string {
	return version.ReplaceAllString(strings.TrimPrefix(id, "claude-"), "-$1.$2")
}

// Tokens renders a count short: 950, 463k, 1.2M.
func Tokens(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d", n)
	case n < 1_000_000:
		return fmt.Sprintf("%dk", n/1000)
	default:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	}
}

// Dollars renders an estimate: ≈$8.93.
func Dollars(d float64) string { return fmt.Sprintf("≈$%.2f", d) }
