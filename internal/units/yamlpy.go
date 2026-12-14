package units

// A YAML reader and writer that behave like PyYAML (safe_load and
// safe_dump(sort_keys=False, allow_unicode=True, default_flow_style=None,
// width=100000)). The Python cockpit helper writes the same unit files, so a
// file written here must be byte-identical to what it would write: key order,
// flow style for scalar-only collections, and PyYAML's quoting rules.
//
// Values: nil, bool, string, Int, float64, Stamp, *List and *Map.

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Int is an integer, kept as its decimal text (arbitrary size, like Python).
type Int string

// Stamp is a date or timestamp, kept as PyYAML writes it.
type Stamp string

// List is a YAML sequence. It is a pointer type so a change is seen by every
// holder, like a Python list.
type List struct{ Items []any }

// Map is a YAML mapping that keeps its key order. Keys are scalars.
type Map struct{ Keys, Vals []any }

// NewMap returns an empty map.
func NewMap() *Map { return &Map{} }

func (m *Map) index(key any) int {
	for i, k := range m.Keys {
		if k == key {
			return i
		}
	}
	return -1
}

// Get returns the value of a string key.
func (m *Map) Get(key string) (any, bool) {
	if i := m.index(key); i >= 0 {
		return m.Vals[i], true
	}
	return nil, false
}

// Val is Get without the flag: nil when the key is missing.
func (m *Map) Val(key string) any { v, _ := m.Get(key); return v }

// Has reports whether a string key is present.
func (m *Map) Has(key string) bool { return m.index(key) >= 0 }

// Set replaces the value of a key in place, or appends the key.
func (m *Map) Set(key string, v any) { m.setAny(key, v) }

func (m *Map) setAny(key, v any) {
	if i := m.index(key); i >= 0 {
		m.Vals[i] = v
		return
	}
	m.Keys, m.Vals = append(m.Keys, key), append(m.Vals, v)
}

// Delete removes a string key and returns its value (and whether it existed).
func (m *Map) Delete(key string) (any, bool) {
	i := m.index(key)
	if i < 0 {
		return nil, false
	}
	v := m.Vals[i]
	m.Keys = append(m.Keys[:i:i], m.Keys[i+1:]...)
	m.Vals = append(m.Vals[:i:i], m.Vals[i+1:]...)
	return v, true
}

// Len is the number of keys.
func (m *Map) Len() int { return len(m.Keys) }

// StrList builds a list of strings.
func StrList(ss ...string) *List {
	l := &List{Items: make([]any, 0, len(ss))}
	for _, s := range ss {
		l.Items = append(l.Items, s)
	}
	return l
}

// --- reading ------------------------------------------------------------------

// PyYAML's implicit resolvers, in registration order.
var implicitResolvers = []struct {
	kind  string
	first string // possible first characters; "" in the set means the empty string
	re    *regexp.Regexp
}{
	{"bool", "yYnNtTfFoO", regexp.MustCompile(`^(?:yes|Yes|YES|no|No|NO|true|True|TRUE|false|False|FALSE|on|On|ON|off|Off|OFF)$`)},
	{"float", "-+0123456789.", regexp.MustCompile(`^(?:[-+]?(?:[0-9][0-9_]*)\.[0-9_]*(?:[eE][-+][0-9]+)?|\.[0-9][0-9_]*(?:[eE][-+][0-9]+)?|[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+\.[0-9_]*|[-+]?\.(?:inf|Inf|INF)|\.(?:nan|NaN|NAN))$`)},
	{"int", "-+0123456789", regexp.MustCompile(`^(?:[-+]?0b[0-1_]+|[-+]?0[0-7_]+|[-+]?(?:0|[1-9][0-9_]*)|[-+]?0x[0-9a-fA-F_]+|[-+]?[1-9][0-9_]*(?::[0-5]?[0-9])+)$`)},
	{"merge", "<", regexp.MustCompile(`^(?:<<)$`)},
	{"null", "~nN\x00", regexp.MustCompile(`^(?:~|null|Null|NULL|)$`)},
	{"timestamp", "0123456789", regexp.MustCompile(`^(?:[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]|[0-9][0-9][0-9][0-9]-[0-9][0-9]?-[0-9][0-9]?(?:[Tt]|[ \t]+)[0-9][0-9]?:[0-9][0-9]:[0-9][0-9](?:\.[0-9]*)?(?:[ \t]*(?:Z|[-+][0-9][0-9]?(?::[0-9][0-9])?))?)$`)},
	{"value", "=", regexp.MustCompile(`^(?:=)$`)},
}

// implicitKind is the type PyYAML gives a plain scalar: "str" when no
// resolver matches. Python's "$" also matches before a final newline; a
// scalar with a newline is never written plain, so that cannot matter here.
func implicitKind(s string) string {
	first := "\x00"
	if s != "" {
		first = s[:1]
	}
	for _, r := range implicitResolvers {
		if strings.Contains(r.first, first) && r.re.MatchString(s) {
			return r.kind
		}
	}
	return "str"
}

// ParseFront reads frontmatter text like yaml.safe_load(text) or {}: it
// returns a map, and an error for invalid YAML or a document that is not a
// mapping.
func ParseFront(text string) (*Map, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, err
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		return NewMap(), nil
	}
	v, err := fromNode(doc.Content[0])
	if err != nil {
		return nil, err
	}
	m, ok := v.(*Map)
	if !ok {
		if falsy(v) {
			return NewMap(), nil
		}
		return nil, fmt.Errorf("not a mapping")
	}
	return m, nil
}

func falsy(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	case Int:
		return x == "0"
	case float64:
		return x == 0
	case *List:
		return len(x.Items) == 0
	case *Map:
		return x.Len() == 0
	}
	return false
}

func fromNode(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.AliasNode:
		return nil, fmt.Errorf("aliases are not supported")
	case yaml.SequenceNode:
		l := &List{Items: []any{}}
		for _, c := range n.Content {
			v, err := fromNode(c)
			if err != nil {
				return nil, err
			}
			l.Items = append(l.Items, v)
		}
		return l, nil
	case yaml.MappingNode:
		m := NewMap()
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, err := fromNode(n.Content[i])
			if err != nil {
				return nil, err
			}
			switch k.(type) {
			case *List, *Map:
				return nil, fmt.Errorf("a mapping key must be a scalar")
			}
			if n.Content[i].Kind == yaml.ScalarNode && n.Content[i].Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) == 0 && n.Content[i].Value == "<<" {
				return nil, fmt.Errorf("merge keys are not supported")
			}
			v, err := fromNode(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			m.setAny(k, v)
		}
		return m, nil
	case yaml.ScalarNode:
		if n.Style&yaml.TaggedStyle != 0 {
			if n.Tag == "!!str" {
				return n.Value, nil
			}
			return nil, fmt.Errorf("tag %s is not supported", n.Tag)
		}
		if n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
			return n.Value, nil
		}
		return plainValue(n.Value)
	}
	return nil, fmt.Errorf("unsupported YAML")
}

func plainValue(s string) (any, error) {
	switch implicitKind(s) {
	case "bool":
		switch strings.ToLower(s) {
		case "yes", "true", "on":
			return true, nil
		}
		return false, nil
	case "null":
		return nil, nil
	case "int":
		return pyInt(s), nil
	case "float":
		return pyFloat(s), nil
	case "timestamp":
		return pyTimestamp(s), nil
	case "merge", "value":
		return nil, fmt.Errorf("unsupported value %q", s)
	}
	return s, nil
}

func pyInt(s string) Int {
	s = strings.ReplaceAll(s, "_", "")
	sign := 1
	if s[0] == '-' {
		sign = -1
	}
	if s[0] == '+' || s[0] == '-' {
		s = s[1:]
	}
	n := new(big.Int)
	switch {
	case s == "0":
	case strings.HasPrefix(s, "0b"):
		n.SetString(s[2:], 2)
	case strings.HasPrefix(s, "0x"):
		n.SetString(s[2:], 16)
	case s[0] == '0':
		n.SetString(s, 8)
	case strings.Contains(s, ":"):
		parts := strings.Split(s, ":")
		base := big.NewInt(1)
		for i := len(parts) - 1; i >= 0; i-- {
			d, _ := new(big.Int).SetString(parts[i], 10)
			n.Add(n, d.Mul(d, base))
			base = new(big.Int).Mul(base, big.NewInt(60))
		}
	default:
		n.SetString(s, 10)
	}
	if sign < 0 {
		n.Neg(n)
	}
	return Int(n.String())
}

func pyFloat(s string) float64 {
	s = strings.ToLower(strings.ReplaceAll(s, "_", ""))
	sign := 1.0
	if s[0] == '-' {
		sign = -1
	}
	if s[0] == '+' || s[0] == '-' {
		s = s[1:]
	}
	switch {
	case s == ".inf":
		return sign * math.Inf(1)
	case s == ".nan":
		return math.NaN()
	case strings.Contains(s, ":"):
		parts := strings.Split(s, ":")
		v, base := 0.0, 1.0
		for i := len(parts) - 1; i >= 0; i-- {
			d, _ := strconv.ParseFloat(parts[i], 64)
			v += d * base
			base *= 60
		}
		return sign * v
	}
	f, _ := strconv.ParseFloat(s, 64)
	return sign * f
}

var timestampRe = regexp.MustCompile(`^([0-9][0-9][0-9][0-9])-([0-9][0-9]?)-([0-9][0-9]?)(?:(?:[Tt]|[ \t]+)([0-9][0-9]?):([0-9][0-9]):([0-9][0-9])(?:\.([0-9]*))?(?:[ \t]*(Z|([-+])([0-9][0-9]?)(?::([0-9][0-9]))?))?)?$`)

// pyTimestamp is what datetime.date.isoformat() or datetime.isoformat(' ')
// prints for the value PyYAML builds from it.
func pyTimestamp(s string) Stamp {
	m := timestampRe.FindStringSubmatch(s)
	if m == nil {
		return Stamp(s)
	}
	atoi := func(x string) int { n, _ := strconv.Atoi(x); return n }
	date := fmt.Sprintf("%04d-%02d-%02d", atoi(m[1]), atoi(m[2]), atoi(m[3]))
	if m[4] == "" {
		return Stamp(date)
	}
	out := fmt.Sprintf("%s %02d:%02d:%02d", date, atoi(m[4]), atoi(m[5]), atoi(m[6]))
	if frac := m[7]; frac != "" {
		if len(frac) > 6 {
			frac = frac[:6]
		}
		frac += strings.Repeat("0", 6-len(frac))
		if frac != "000000" {
			out += "." + frac
		}
	}
	switch {
	case m[9] != "":
		h, mi := atoi(m[10]), atoi(m[11])
		out += fmt.Sprintf("%s%02d:%02d", m[9], h, mi)
	case m[8] == "Z":
		out += "+00:00"
	}
	return Stamp(out)
}

// --- writing --------------------------------------------------------------------

// DumpFront is yaml.safe_dump(meta, sort_keys=False, allow_unicode=True,
// default_flow_style=None, width=100000).
func DumpFront(m *Map) string {
	e := newEmitter()
	e.document(m)
	return e.out.String()
}

type scalarAnalysis struct {
	scalar                                             []rune
	empty, multiline                                   bool
	allowFlowPlain, allowBlockPlain, allowSingleQuoted bool
	allowBlock                                         bool
}

type emitter struct {
	out                                   strings.Builder
	indent                                int // -1: none
	indents                               []int
	flowLevel                             int
	column                                int
	whitespace, indention                 bool
	rootCtx, seqCtx, mapCtx, simpleKeyCtx bool
	bestIndent, bestWidth                 int
	analysis                              *scalarAnalysis
}

func newEmitter() *emitter {
	return &emitter{indent: -1, whitespace: true, indention: true, bestIndent: 2, bestWidth: 100000}
}

func (e *emitter) document(root any) {
	e.node(root, true, false, false, false)
	e.writeIndent()
}

// scalarOf returns the text of a scalar value and whether a plain scalar of
// that text resolves to its own type (implicit[0]); strings quote anything
// that would read as another type.
func scalarOf(v any) (text string, plainImplicit bool) {
	switch x := v.(type) {
	case nil:
		return "null", true
	case bool:
		if x {
			return "true", true
		}
		return "false", true
	case Int:
		return string(x), true
	case float64:
		return floatRepr(x), true
	case Stamp:
		return string(x), true
	case string:
		return x, implicitKind(x) == "str"
	}
	return fmt.Sprint(v), true
}

// floatRepr is PyYAML's representation of a float.
func floatRepr(f float64) string {
	switch {
	case math.IsNaN(f):
		return ".nan"
	case math.IsInf(f, 1):
		return ".inf"
	case math.IsInf(f, -1):
		return "-.inf"
	}
	// Python's repr: shortest digits; exponent form below 1e-4 and from 1e16.
	e := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde+XX
	mant, exps, _ := strings.Cut(e, "e")
	exp, _ := strconv.Atoi(exps)
	neg := strings.HasPrefix(mant, "-")
	digits := strings.ReplaceAll(strings.TrimPrefix(mant, "-"), ".", "")
	var s string
	if exp >= -4 && exp < 16 {
		switch {
		case exp < 0:
			s = "0." + strings.Repeat("0", -exp-1) + digits
		case len(digits) <= exp+1:
			s = digits + strings.Repeat("0", exp+1-len(digits)) + ".0"
		default:
			s = digits[:exp+1] + "." + digits[exp+1:]
		}
	} else {
		s = digits[:1]
		if len(digits) > 1 {
			s += "." + digits[1:]
		} else {
			s += ".0"
		}
		sign := "+"
		if exp < 0 {
			sign, exp = "-", -exp
		}
		s += fmt.Sprintf("e%s%02d", sign, exp)
	}
	if neg {
		s = "-" + s
	}
	return s
}

func isScalar(v any) bool {
	switch v.(type) {
	case *List, *Map:
		return false
	}
	return true
}

func flowStyle(v any) bool {
	switch x := v.(type) {
	case *List:
		for _, it := range x.Items {
			if !isScalar(it) {
				return false
			}
		}
		return true
	case *Map:
		for i := range x.Keys {
			if !isScalar(x.Keys[i]) || !isScalar(x.Vals[i]) {
				return false
			}
		}
		return true
	}
	return false
}

func (e *emitter) node(v any, root, seq, mapping, simpleKey bool) {
	e.rootCtx, e.seqCtx, e.mapCtx, e.simpleKeyCtx = root, seq, mapping, simpleKey
	switch x := v.(type) {
	case *List:
		if e.flowLevel > 0 || flowStyle(x) {
			e.flowSequence(x)
		} else {
			e.blockSequence(x)
		}
	case *Map:
		if e.flowLevel > 0 || flowStyle(x) {
			e.flowMapping(x)
		} else {
			e.blockMapping(x)
		}
	default:
		e.scalar(v)
	}
}

func (e *emitter) increaseIndent(flow, indentless bool) {
	e.indents = append(e.indents, e.indent)
	if e.indent < 0 {
		if flow {
			e.indent = e.bestIndent
		} else {
			e.indent = 0
		}
	} else if !indentless {
		e.indent += e.bestIndent
	}
}

func (e *emitter) popIndent() {
	e.indent = e.indents[len(e.indents)-1]
	e.indents = e.indents[:len(e.indents)-1]
}

func (e *emitter) flowSequence(l *List) {
	e.writeIndicator("[", true, true, false)
	e.flowLevel++
	e.increaseIndent(true, false)
	for i, it := range l.Items {
		if i > 0 {
			e.writeIndicator(",", false, false, false)
		}
		if e.column > e.bestWidth {
			e.writeIndent()
		}
		e.node(it, false, true, false, false)
	}
	e.popIndent()
	e.flowLevel--
	e.writeIndicator("]", false, false, false)
}

func (e *emitter) flowMapping(m *Map) {
	e.writeIndicator("{", true, true, false)
	e.flowLevel++
	e.increaseIndent(true, false)
	for i := range m.Keys {
		if i > 0 {
			e.writeIndicator(",", false, false, false)
		}
		if e.column > e.bestWidth {
			e.writeIndent()
		}
		if e.simpleKey(m.Keys[i]) {
			e.node(m.Keys[i], false, false, true, true)
			e.writeIndicator(":", false, false, false)
			e.node(m.Vals[i], false, false, true, false)
		} else {
			e.writeIndicator("?", true, false, false)
			e.node(m.Keys[i], false, false, true, false)
			if e.column > e.bestWidth {
				e.writeIndent()
			}
			e.writeIndicator(":", true, false, false)
			e.node(m.Vals[i], false, false, true, false)
		}
	}
	e.popIndent()
	e.flowLevel--
	e.writeIndicator("}", false, false, false)
}

func (e *emitter) blockSequence(l *List) {
	indentless := e.mapCtx && !e.indention
	e.increaseIndent(false, indentless)
	for _, it := range l.Items {
		e.writeIndent()
		e.writeIndicator("-", true, false, true)
		e.node(it, false, true, false, false)
	}
	e.popIndent()
}

func (e *emitter) blockMapping(m *Map) {
	e.increaseIndent(false, false)
	for i := range m.Keys {
		e.writeIndent()
		if e.simpleKey(m.Keys[i]) {
			e.node(m.Keys[i], false, false, true, true)
			e.writeIndicator(":", false, false, false)
			e.node(m.Vals[i], false, false, true, false)
		} else {
			e.writeIndicator("?", true, false, true)
			e.node(m.Keys[i], false, false, true, false)
			e.writeIndent()
			e.writeIndicator(":", true, false, true)
			e.node(m.Vals[i], false, false, true, false)
		}
	}
	e.popIndent()
}

// simpleKey is check_simple_key: a short single-line scalar (or an empty collection).
func (e *emitter) simpleKey(k any) bool {
	text, _ := scalarOf(k)
	a := analyzeScalar(text)
	return len(a.scalar) < 128 && !a.empty && !a.multiline
}

func (e *emitter) scalar(v any) {
	text, implicit0 := scalarOf(v)
	a := analyzeScalar(text)
	e.increaseIndent(true, false)
	style := e.chooseStyle(a, implicit0)
	if _, ok := v.(Stamp); ok && style != 0 {
		// Quoted, a timestamp keeps its tag (a datetime in a flow collection).
		e.writeIndicator("!!timestamp", true, false, false)
	}
	switch style {
	case '"':
		e.writeDoubleQuoted(a.scalar, !e.simpleKeyCtx)
	case '\'':
		e.writeSingleQuoted(a.scalar, !e.simpleKeyCtx)
	default:
		e.writePlain(a.scalar, !e.simpleKeyCtx)
	}
	e.popIndent()
}

func (e *emitter) chooseStyle(a *scalarAnalysis, implicit0 bool) rune {
	if implicit0 {
		if !(e.simpleKeyCtx && (a.empty || a.multiline)) &&
			((e.flowLevel > 0 && a.allowFlowPlain) || (e.flowLevel == 0 && a.allowBlockPlain)) {
			return 0
		}
	}
	if a.allowSingleQuoted && !(e.simpleKeyCtx && a.multiline) {
		return '\''
	}
	return '"'
}

func isWS(r rune) bool {
	return r == 0 || r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == 0x85 || r == 0x2028 || r == 0x2029
}

func isBreak(r rune) bool { return r == '\n' || r == 0x85 || r == 0x2028 || r == 0x2029 }

func analyzeScalar(text string) *scalarAnalysis {
	s := []rune(text)
	if len(s) == 0 {
		return &scalarAnalysis{scalar: s, empty: true, allowBlockPlain: true, allowSingleQuoted: true}
	}
	var blockInd, flowInd, lineBreaks, special bool
	var leadingSpace, leadingBreak, trailingSpace, trailingBreak, breakSpace, spaceBreak bool
	if strings.HasPrefix(text, "---") || strings.HasPrefix(text, "...") {
		blockInd, flowInd = true, true
	}
	precededByWS := true
	followedByWS := len(s) == 1 || isWS(s[1])
	prevSpace, prevBreak := false, false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if i == 0 {
			if strings.ContainsRune("#,[]{}&*!|>'\"%@`", ch) {
				flowInd, blockInd = true, true
			}
			if ch == '?' || ch == ':' {
				flowInd = true
				if followedByWS {
					blockInd = true
				}
			}
			if ch == '-' && followedByWS {
				flowInd, blockInd = true, true
			}
		} else {
			if strings.ContainsRune(",?[]{}", ch) {
				flowInd = true
			}
			if ch == ':' {
				flowInd = true
				if followedByWS {
					blockInd = true
				}
			}
			if ch == '#' && precededByWS {
				flowInd, blockInd = true, true
			}
		}
		if isBreak(ch) {
			lineBreaks = true
		}
		if !(ch == '\n' || (ch >= 0x20 && ch <= 0x7E)) {
			if (ch == 0x85 || (ch >= 0xA0 && ch <= 0xD7FF) || (ch >= 0xE000 && ch <= 0xFFFD) ||
				(ch >= 0x10000 && ch < 0x10ffff)) && ch != 0xFEFF {
				// unicode, allowed (allow_unicode)
			} else {
				special = true
			}
		}
		switch {
		case ch == ' ':
			if i == 0 {
				leadingSpace = true
			}
			if i == len(s)-1 {
				trailingSpace = true
			}
			if prevBreak {
				breakSpace = true
			}
			prevSpace, prevBreak = true, false
		case isBreak(ch):
			if i == 0 {
				leadingBreak = true
			}
			if i == len(s)-1 {
				trailingBreak = true
			}
			if prevSpace {
				spaceBreak = true
			}
			prevSpace, prevBreak = false, true
		default:
			prevSpace, prevBreak = false, false
		}
		precededByWS = isWS(ch)
		followedByWS = i+2 >= len(s) || isWS(s[i+2])
	}
	a := &scalarAnalysis{scalar: s, multiline: lineBreaks,
		allowFlowPlain: true, allowBlockPlain: true, allowSingleQuoted: true, allowBlock: true}
	if leadingSpace || leadingBreak || trailingSpace || trailingBreak {
		a.allowFlowPlain, a.allowBlockPlain = false, false
	}
	if trailingSpace {
		a.allowBlock = false
	}
	if breakSpace {
		a.allowFlowPlain, a.allowBlockPlain, a.allowSingleQuoted = false, false, false
	}
	if spaceBreak || special {
		a.allowFlowPlain, a.allowBlockPlain, a.allowSingleQuoted, a.allowBlock = false, false, false, false
	}
	if lineBreaks {
		a.allowFlowPlain, a.allowBlockPlain = false, false
	}
	if flowInd {
		a.allowFlowPlain = false
	}
	if blockInd {
		a.allowBlockPlain = false
	}
	return a
}

func (e *emitter) put(s string) {
	e.out.WriteString(s)
}

func (e *emitter) writeIndicator(ind string, needWS, whitespace, indention bool) {
	data := ind
	if !e.whitespace && needWS {
		data = " " + ind
	}
	e.whitespace = whitespace
	e.indention = e.indention && indention
	e.column += len([]rune(data))
	e.put(data)
}

func (e *emitter) writeIndent() {
	indent := e.indent
	if indent < 0 {
		indent = 0
	}
	if !e.indention || e.column > indent || (e.column == indent && !e.whitespace) {
		e.writeLineBreak("\n")
	}
	if e.column < indent {
		e.whitespace = true
		e.put(strings.Repeat(" ", indent-e.column))
		e.column = indent
	}
}

func (e *emitter) writeLineBreak(data string) {
	e.whitespace, e.indention = true, true
	e.column = 0
	e.put(data)
}

func (e *emitter) writeRaw(r []rune) {
	e.column += len(r)
	e.put(string(r))
}

func (e *emitter) writeSingleQuoted(text []rune, split bool) {
	e.writeIndicator("'", true, false, false)
	spaces, breaks := false, false
	start, end := 0, 0
	for end <= len(text) {
		var ch rune
		hasCh := end < len(text)
		if hasCh {
			ch = text[end]
		}
		switch {
		case spaces:
			if !hasCh || ch != ' ' {
				if start+1 == end && e.column > e.bestWidth && split && start != 0 && end != len(text) {
					e.writeIndent()
				} else {
					e.writeRaw(text[start:end])
				}
				start = end
			}
		case breaks:
			if !hasCh || !isBreak(ch) {
				if text[start] == '\n' {
					e.writeLineBreak("\n")
				}
				for _, br := range text[start:end] {
					if br == '\n' {
						e.writeLineBreak("\n")
					} else {
						e.writeLineBreak(string(br))
					}
				}
				e.writeIndent()
				start = end
			}
		default:
			if !hasCh || ch == ' ' || isBreak(ch) || ch == '\'' {
				if start < end {
					e.writeRaw(text[start:end])
					start = end
				}
			}
		}
		if hasCh && ch == '\'' {
			e.column += 2
			e.put("''")
			start = end + 1
		}
		if hasCh {
			spaces = ch == ' '
			breaks = isBreak(ch)
		}
		end++
	}
	e.writeIndicator("'", false, false, false)
}

var escapeReplacements = map[rune]string{
	0: "0", 7: "a", 8: "b", 9: "t", 10: "n", 11: "v", 12: "f", 13: "r", 0x1B: "e",
	'"': "\"", '\\': "\\", 0x85: "N", 0xA0: "_", 0x2028: "L", 0x2029: "P",
}

func (e *emitter) writeDoubleQuoted(text []rune, split bool) {
	e.writeIndicator("\"", true, false, false)
	start, end := 0, 0
	for end <= len(text) {
		var ch rune
		hasCh := end < len(text)
		if hasCh {
			ch = text[end]
		}
		if !hasCh || ch == '"' || ch == '\\' || ch == 0x85 || ch == 0x2028 || ch == 0x2029 || ch == 0xFEFF ||
			!((ch >= 0x20 && ch <= 0x7E) || (ch >= 0xA0 && ch <= 0xD7FF) || (ch >= 0xE000 && ch <= 0xFFFD)) {
			if start < end {
				e.writeRaw(text[start:end])
				start = end
			}
			if hasCh {
				var data string
				if r, ok := escapeReplacements[ch]; ok {
					data = "\\" + r
				} else if ch <= 0xFF {
					data = fmt.Sprintf("\\x%02X", ch)
				} else if ch <= 0xFFFF {
					data = fmt.Sprintf("\\u%04X", ch)
				} else {
					data = fmt.Sprintf("\\U%08X", ch)
				}
				e.column += len(data)
				e.put(data)
				start = end + 1
			}
		}
		if 0 < end && end < len(text)-1 && ((hasCh && ch == ' ') || start >= end) &&
			e.column+(end-start) > e.bestWidth && split {
			data := string(text[start:end]) + "\\"
			if start < end {
				start = end
			}
			e.column += len([]rune(data))
			e.put(data)
			e.writeIndent()
			e.whitespace, e.indention = false, false
			if text[start] == ' ' {
				e.column++
				e.put("\\")
			}
		}
		end++
	}
	e.writeIndicator("\"", false, false, false)
}

func (e *emitter) writePlain(text []rune, split bool) {
	if len(text) == 0 {
		return
	}
	if !e.whitespace {
		e.column++
		e.put(" ")
	}
	e.whitespace, e.indention = false, false
	spaces, breaks := false, false
	start, end := 0, 0
	for end <= len(text) {
		var ch rune
		hasCh := end < len(text)
		if hasCh {
			ch = text[end]
		}
		switch {
		case spaces:
			if !hasCh || ch != ' ' {
				if start+1 == end && e.column > e.bestWidth && split {
					e.writeIndent()
					e.whitespace, e.indention = false, false
				} else {
					e.writeRaw(text[start:end])
				}
				start = end
			}
		case breaks:
			if !hasCh || !isBreak(ch) {
				if text[start] == '\n' {
					e.writeLineBreak("\n")
				}
				for _, br := range text[start:end] {
					if br == '\n' {
						e.writeLineBreak("\n")
					} else {
						e.writeLineBreak(string(br))
					}
				}
				e.writeIndent()
				e.whitespace, e.indention = false, false
				start = end
			}
		default:
			if !hasCh || ch == ' ' || isBreak(ch) {
				e.writeRaw(text[start:end])
				start = end
			}
		}
		if hasCh {
			spaces = ch == ' '
			breaks = isBreak(ch)
		}
		end++
	}
}
