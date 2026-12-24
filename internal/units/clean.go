package units

import (
	"fmt"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Limits, as in the helper.
const (
	MaxTask  = 300
	MaxTasks = 200
	MaxURL   = 2000
	MaxLinks = 50
	MaxRepos = 50
	// MaxSessionChanges is the most changes one update may hold.
	MaxSessionChanges = 50
)

// Reject is a write that is refused; its message goes to the page.
type Reject struct{ Msg string }

func (r *Reject) Error() string { return r.Msg }

func reject(format string, a ...any) *Reject { return &Reject{Msg: fmt.Sprintf(format, a...)} }

// pyStr is Python's str() of a YAML value, as far as unit files need it.
func pyStr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case string:
		return x
	case Int:
		return string(x)
	case Stamp:
		return string(x)
	case float64:
		s := floatRepr(x)
		switch s {
		case ".nan":
			return "nan"
		case ".inf":
			return "inf"
		case "-.inf":
			return "-inf"
		}
		return strings.Replace(s, ".0e", "e", 1)
	}
	return fmt.Sprint(v)
}

// kebab is the unit slug for a name.
func kebab(text string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(text) {
		if r < 0x80 {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	t := nonSlugRe.ReplaceAllString(b.String(), "-")
	t = strings.Trim(t, "-")
	if t == "" {
		return "unit"
	}
	return t
}

var nonSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

// isOtherC reports category C (Cc, Cf, Cs, Co, Cn) like Python's unicodedata.
func isOtherC(r rune) bool {
	if unicode.In(r, unicode.C) {
		return true
	}
	return !unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Z)
}

// cleanName checks a name or label: text of 1 to 80 characters, one line.
func cleanName(v any, what string) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", reject("the %s must be text", what)
	}
	name := strings.TrimSpace(s)
	if n := utf8.RuneCountInString(name); n < 1 || n > 80 {
		return "", reject("the %s must be 1 to 80 characters", what)
	}
	for _, r := range name {
		if isOtherC(r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return "", reject("the %s must not contain newlines or control characters", what)
		}
	}
	return name, nil
}

// cleanRepo is a repo as units name it: the name of its folder. A path
// (/Users/me/git/shop, ~/git/shop/) gives its last folder.
func cleanRepo(v any) (string, error) {
	name, err := cleanName(v, "repo")
	if err != nil {
		return "", err
	}
	name = path.Base(name)
	if name == "/" || name == "." || name == ".." || name == "~" {
		return "", reject("the repo must be the name of a folder, such as webshop")
	}
	return name, nil
}

var hostNameRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?$`)

// splitURL is the part of Python's urlsplit the checks need: the netloc
// (between "//" and the first "/", "?" or "#") and the path. ok is false for
// a URL that urlsplit (or its port or hostname) refuses.
func splitURL(u string) (netloc, path string, ok bool) {
	i := strings.Index(u, "://")
	if i < 0 {
		return "", u, true
	}
	rest := u[i+3:]
	end := len(rest)
	if j := strings.IndexAny(rest, "/?#"); j >= 0 {
		end = j
	}
	netloc, rest = rest[:end], rest[end:]
	if j := strings.IndexAny(rest, "?#"); j >= 0 {
		rest = rest[:j]
	}
	path = rest
	if strings.Contains(netloc, "[") != strings.Contains(netloc, "]") {
		return "", "", false
	}
	return netloc, path, true
}

// hostPort is the hostname (lowercase) and the port check of a netloc.
func hostPort(netloc string) (host string, ok bool) {
	info := netloc[strings.LastIndex(netloc, "@")+1:]
	if strings.Contains(info, "[") {
		// An IPv6 literal: the helper's hostname check refuses it anyway.
		host, _, _ = strings.Cut(strings.TrimPrefix(info, "["), "]")
		return strings.ToLower(host), true
	}
	host, port, _ := strings.Cut(info, ":")
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 0 || n > 65535 || strings.ContainsAny(port, "+-_ ") {
			return "", false
		}
	}
	return strings.ToLower(host), true
}

// cleanURL accepts an https URL, ASCII, without whitespace, control or markup characters.
// validPath is an absolute path on the Mac as a `path` link holds it: clean
// (no "..", "." or doubled slashes), printable, at most MaxURL characters.
func validPath(p string) bool {
	if !strings.HasPrefix(p, "/") || p == "/" || utf8.RuneCountInString(p) > MaxURL || path.Clean(p) != p {
		return false
	}
	for _, r := range p {
		if r < 32 || r == 127 || !unicode.IsPrint(r) && r != ' ' {
			return false
		}
	}
	return true
}

// cleanPath checks a `path` link typed on the page.
func cleanPath(s string) (string, error) {
	p := strings.TrimSpace(s)
	if !validPath(p) {
		return "", reject("a folder or file must be an absolute path such as /Users/me/notes, without .. or //")
	}
	return p, nil
}

func cleanURL(v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", reject("the link must be text")
	}
	url := strings.TrimSpace(s)
	if url == "" || utf8.RuneCountInString(url) > MaxURL {
		return "", reject("the link must be 1 to %d characters", MaxURL)
	}
	for _, r := range url {
		if r >= 0x80 || r <= 32 || r == 127 || strings.ContainsRune("\"<>\\`", r) {
			return "", reject("the link contains characters that are not allowed")
		}
	}
	netloc, _, ok := splitURL(url)
	var host string
	if ok {
		host, ok = hostPort(netloc)
	}
	if !ok {
		return "", reject("that is not a valid link")
	}
	if !strings.HasPrefix(strings.ToLower(url), "https://") {
		return "", reject("the link must start with https://")
	}
	if host == "" || !hostNameRe.MatchString(host) || strings.Contains(netloc, "@") {
		return "", reject("that is not a valid link")
	}
	return url, nil
}

var (
	slackHostRe  = regexp.MustCompile(`^[a-z0-9-]+\.slack\.com$`)
	slackPathRe  = regexp.MustCompile(`^/archives/([CDG][A-Z0-9]{6,20})(?:/p(\d{10,20}))?/?$`)
	pathPartRe   = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	githubReserv = map[string]bool{"orgs": true, "settings": true, "marketplace": true, "features": true, "about": true,
		"pricing": true, "topics": true, "explore": true, "notifications": true, "sponsors": true, "login": true,
		"signup": true, "enterprise": true, "apps": true, "users": true, "search": true, "pulls": true, "issues": true,
		"codespaces": true, "new": true, "organizations": true, "collections": true, "trending": true, "events": true,
		"security": true}
)

// linkKind is the kind and default label of a link, from the URL alone: Slack,
// GitHub and GitLab are recognised, anything else is a plain link.
func linkKind(url string) (kind, label string) {
	netloc, path, _ := splitURL(url)
	host, _ := hostPort(netloc)
	if slackHostRe.MatchString(host) {
		if m := slackPathRe.FindStringSubmatch(path); m != nil {
			if m[2] != "" {
				return "slack-thread", "Slack thread"
			}
			switch m[1][0] {
			case 'C':
				return "slack-channel", "Slack channel"
			case 'D':
				return "slack-dm", "Slack DM"
			default:
				return "slack-group", "Slack group DM"
			}
		}
	}
	var seg []string
	for _, p := range strings.Split(path, "/") {
		if p != "" {
			seg = append(seg, p)
		}
	}
	var k, l string
	switch {
	case host == "github.com":
		k, l = githubKind(seg)
	case host == "gitlab.com" || hasGitlabLabel(host):
		k, l = gitlabKind(seg)
	}
	if k != "" {
		return k, l
	}
	return "link", host
}

// hasGitlabLabel is "gitlab" in host.split(".")[:-2].
func hasGitlabLabel(host string) bool {
	parts := strings.Split(host, ".")
	for i := 0; i < len(parts)-2; i++ {
		if parts[i] == "gitlab" {
			return true
		}
	}
	return false
}

func stripGit(name string) string {
	if strings.HasSuffix(name, ".git") && len(name) > 4 {
		return name[:len(name)-4]
	}
	return name
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func githubKind(seg []string) (string, string) {
	if len(seg) < 2 || githubReserv[strings.ToLower(seg[0])] || !pathPartRe.MatchString(seg[0]) || !pathPartRe.MatchString(seg[1]) {
		return "", ""
	}
	owner, repo := seg[0], stripGit(seg[1])
	if len(seg) >= 4 && (seg[2] == "pull" || seg[2] == "issues") && isDigits(seg[3]) {
		if seg[2] == "pull" {
			return "github-pr", repo + "#" + seg[3]
		}
		return "github-issue", repo + "#" + seg[3]
	}
	return "github-repo", owner + "/" + repo
}

func gitlabKind(seg []string) (string, string) {
	var rest []string
	for i, p := range seg {
		if p == "-" {
			seg, rest = seg[:i], seg[i+1:]
			break
		}
	}
	if len(seg) < 2 {
		return "", ""
	}
	for _, p := range seg {
		if !pathPartRe.MatchString(p) {
			return "", ""
		}
	}
	project := stripGit(seg[len(seg)-1])
	if len(rest) >= 2 && isDigits(rest[1]) {
		switch rest[0] {
		case "merge_requests":
			return "gitlab-mr", project + "!" + rest[1]
		case "issues":
			return "gitlab-issue", project + "#" + rest[1]
		}
	}
	return "gitlab-repo", project
}

// cleanTask checks task text as typed on the page: one line, with an optional
// (owner) and (due YYYY-MM-DD).
func cleanTask(v any) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", reject("the task must be text")
	}
	value := strings.TrimSpace(s)
	if n := utf8.RuneCountInString(value); n < 1 || n > MaxTask {
		return "", reject("the task must be 1 to %d characters", MaxTask)
	}
	for _, r := range value {
		if unicode.Is(unicode.Cc, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) || (r >= 0xD800 && r <= 0xDFFF) {
			return "", reject("the task must not contain newlines or control characters")
		}
	}
	t := ParseTask(value, 0)
	if strings.Contains(value, "(due ") && t.Due == "" {
		return "", reject("write the deadline as (due YYYY-MM-DD)")
	}
	if t.Text == "" {
		return "", reject("the task needs a description")
	}
	return value, nil
}

// parseISODate reads YYYY-MM-DD (or YYYYMMDD) and returns it as YYYY-MM-DD.
func parseISODate(s string) (string, bool) {
	if len(s) == 8 && isDigits(s) {
		s = s[:4] + "-" + s[4:6] + "-" + s[6:]
	}
	if len(s) != 10 || ParseTask("x (due "+s+")", 0).Due == "" {
		return "", false
	}
	return s, true
}

func truthy(v any) bool { return !falsy(v) }

// taskItem is one task, as typed text with the syntax or as {text, owner,
// waiting, due} fields; it returns the text after "- [ ] ".
func taskItem(v any) (string, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return cleanTask(v)
	}
	text, isStr := m["text"].(string)
	var owner, waiting, due any = m["owner"], m["waiting"], m["due"]
	if !isStr {
		return "", reject("the task must be text")
	}
	ownerS, waitS, dueS := "", "", ""
	if truthy(owner) {
		o, err := cleanName(owner, "owner")
		if err != nil {
			return "", err
		}
		if strings.ContainsAny(o, "()") {
			return "", reject("the owner must not contain brackets")
		}
		if strings.EqualFold(o, "me") {
			o = ""
		}
		ownerS = o
	}
	if truthy(waiting) {
		w, err := cleanName(waiting, "'waiting on' name")
		if err != nil {
			return "", err
		}
		if strings.ContainsAny(w, "()") {
			return "", reject("the 'waiting on' name must not contain brackets")
		}
		waitS = w
	}
	if truthy(due) {
		d, isStr := due.(string)
		if isStr {
			d, isStr = parseISODate(d)
		}
		if !isStr {
			return "", reject("the deadline must be a date (YYYY-MM-DD)")
		}
		dueS = d
	}
	if (ownerS != "" || dueS != "" || waitS != "") && ParseTask(text, 0).Text != strings.TrimSpace(text) {
		return "", reject("give owner, waiting on and deadline either in the fields or in the text, not both")
	}
	return cleanTask(composeTask(text, ownerS, dueS, waitS))
}

// composeTask is the text after "- [ ] " for a task.
func composeTask(text, owner, due, waiting string) string {
	out := ""
	if owner != "" {
		out = "(" + owner + ") "
	}
	out += strings.TrimSpace(text)
	if waiting != "" {
		out += " (waiting on " + waiting + ")"
	}
	if due != "" {
		out += " (due " + due + ")"
	}
	return out
}

// asInt reads a JSON number that is a whole number.
func asInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			return int(x), true
		}
	case int:
		return x, true
	}
	return 0, false
}

var (
	tasksHeadingRe = regexp.MustCompile(`^## Open tasks\s*$`)
	taskLineRe     = regexp.MustCompile(`^\s*- \[[ xX]\] `)
)

// addTask returns the body with "- [ ] item" at the end of its "## Open
// tasks" list (the section is added when it is missing).
func addTask(body, item string) string {
	lines := strings.Split(body, "\n")
	head := -1
	for i, l := range lines {
		if tasksHeadingRe.MatchString(l) {
			head = i
			break
		}
	}
	if head < 0 {
		return strings.TrimRight(body, "\n") + "\n\n## Open tasks\n\n- [ ] " + item + "\n"
	}
	end := len(lines)
	for i := head + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	last := -1
	for i := head + 1; i < end; i++ {
		if taskLineRe.MatchString(lines[i]) {
			last = i
		}
	}
	entry := "- [ ] " + item
	if last >= 0 {
		lines = insertAt(lines, last+1, entry)
	} else {
		lines = insertAt(lines, head+1, "", entry)
		if head+3 < len(lines) && strings.TrimSpace(lines[head+3]) != "" {
			lines = insertAt(lines, head+3, "")
		}
	}
	return strings.Join(lines, "\n")
}

func insertAt(lines []string, i int, add ...string) []string {
	out := make([]string, 0, len(lines)+len(add))
	out = append(out, lines[:i]...)
	out = append(out, add...)
	return append(out, lines[i:]...)
}

var emptyTaskRe = regexp.MustCompile(`(?m)^[ \t]*- \[ \][ \t]*\n\n?`)

// newUnitBody is the body of a new unit: the template's, with the name filled
// in and its empty task dropped; a built-in body when there is no template.
func newUnitBody(templateText, name string) string {
	body := ""
	if m := frontRe.FindStringSubmatch(normalizeNewlines(templateText)); m != nil {
		body = m[2]
	}
	if strings.TrimSpace(body) == "" {
		return "\n# " + name + "\n\n## Open tasks\n"
	}
	body = strings.ReplaceAll(body, "{{ name }}", name)
	return emptyTaskRe.ReplaceAllString(body, "")
}
