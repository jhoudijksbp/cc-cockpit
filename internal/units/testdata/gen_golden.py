"""Generates golden.json: what PyYAML writes for the value shapes of unit files.

Run from this folder:  uv run --no-project --with pyyaml python gen_golden.py

Each case is {"name", "value" | "source", "yaml"}:
  value:  a JSON value (object key order kept) the Go test turns into a Map and dumps
  source: YAML text the Go test reads with ParseFront, then dumps
Both must equal "yaml", which is yaml.safe_dump(meta, sort_keys=False, allow_unicode=True,
default_flow_style=None, width=100000), the way the Python cockpit helper writes a unit.
"""
import json

import yaml


def dump(meta):
    return yaml.safe_dump(meta, sort_keys=False, allow_unicode=True, default_flow_style=None, width=100000)


STRINGS = [
    "", " ", "  ", "yes", "Yes", "YES", "No", "no", "TRUE", "true", "False", "on", "On", "off", "OFF", "y", "Y", "n", "N",
    "null", "Null", "NULL", "~", "~a", "123", "-5", "+1", "0", "-0", "0x1F", "0b101", "1_000", "0o7", "017", "08", "1.5", ".5",
    "1.", "1e3", "1e+3", "1.0e+3", "-.inf", ".inf", ".Inf", ".nan", "1:30", "1:30:00", "12:30", "1:30.5", "2024-01-02",
    "2024-01-02 10:00:00", "2024-01-02T10:00:00Z", "- a", "-", "-a", "--", "? a", "?", "?a", ": a", ":", ":a", "a: b", "a:b",
    "a :b", "a:", "a: ", "a #b", "a#b", "#a", "# a", ",a", "a,b", "a, b", "[a]", "a[", "a]", "{a}", "a}", "}", "&a", "*a",
    "!a", "!", "|a", ">a", "%a", "@a", "@", "`a", "'a", "a'b", "a'", "'", "''", '"a', 'a"b', '"', "\\", "a\\b", "---",
    "...", "--- x", "----", "-- a", "a\nb", "a\n", "\na", "a\n\nb", "a\n\n", "a\n b", "a \nb", "a\t\nb", " a", "a ", "a  b",
    "\t", "a\tb", "\ta", "é", "café", "日本語", "😀", "a😀", "\u0085", "a\u2028b", "\u2029", "\ufeff", "\x00", "\x07",
    "\x1b", "\x7f", "\xa0", "a\xa0b", "\x9f", "\ud7ff", "\ue000", "\ufffe", "\uffff", "\U0010fffe", "=", "<<", "<", "a<<",
    "http://x", "https://example.com/a?b=c#d", "C:\\x", "key: value #c", "yes\n", "true ", "null,", "[]", "{}",
    "٣", "1,000", "a" * 200, "word " * 60, "x: " + "y" * 150, "line1\nline2\nline3", "tab\there", "a\rb", "a\r\nb",
    "Fix the invoice export", "(Jan) Send the list (due 2026-12-15)", "Review PR #12 (waiting on Sam)",
    "Billing API", "Shop checkout", "https://example.com/org/repo/-/merge_requests/12", "Slack channel",
    "5d3f0a7e-9c1b-4e52-8a46-0b7e1c2d3f90", "12345678", "1e5", "0x", "e", "E", "t", "T", "f", "F",
]

OTHERS = [None, True, False, 0, 1, -5, 10**20, 1.5, 0.1, -0.5, 100.0, 1e-05, 1e16, 1e22, 123456789.123, 0.0001, 12345678901234567.0, 5e-324]

cases = []


def add(name, value):
    cases.append({"name": name, "value": value, "yaml": dump(value)})


for i, s in enumerate(STRINGS):
    add(f"str-{i}-block", {"k": s})
    add(f"str-{i}-flow", {"k": [s, s]})
    add(f"str-{i}-flowmap", {"k": {"a": s}})
    add(f"str-{i}-key", {s: 1})
    add(f"str-{i}-flowkey", {"k": {s: s}})
    add(f"str-{i}-seqmap", {"links": [{"url": s, "label": s}]})
    add(f"str-{i}-nested", {"k": [[s], {"a": [s]}]})

for i, v in enumerate(OTHERS):
    add(f"other-{i}", {"k": v, "l": [v, v], "m": {"a": v}})

add("empty", {"a": [], "b": {}, "c": [[]], "d": [{}], "e": {"x": []}})
add("nested-lists", {"a": [[1, 2], [3]], "b": [[[1]]], "c": [[], [[]]]})
add("list-of-dicts", {"links": [{"url": "https://example.com/x", "label": "X", "kind": "link"}, {"url": "u", "label": "y"}]})
add("dict-in-dict", {"a": {"b": {"c": 1}}, "d": {"e": "f"}})
add("dict-with-list", {"a": {"b": [1, 2], "c": "d"}, "e": [{"f": [1, {"g": 2}]}]})
add("list-of-dicts-nested", {"a": [{"b": {"c": [1, 2]}, "d": 1}, {"e": [{"f": 1}]}]})
add("deep", {"a": [{"b": [{"c": [{"d": 1}]}]}]})
add("list-of-list-of-dict", {"a": [[{"b": 1}], [{"c": [1]}]]})
add("unit", {
    "name": "Shop checkout", "kind": "customer", "parents": [], "priority": 3, "status": "active",
    "ongoing": True, "repos": ["shop-checkout", "shop-infra"],
    "links": [{"url": "https://github.com/acme/shop/pull/12", "label": "shop#12", "kind": "github-pr"}],
    "tags": ["context-unit"],
})
add("unit-handwritten-launch", {
    "name": "Shop checkout", "kind": "task", "parents": [], "priority": 3, "status": "active",
    "repos": ["shop-checkout"], "launch": {"cwd": "/home/me/shop", "args": ["--yolo", "../shared"]}, "tags": ["context-unit"],
})
add("unit-unicode", {"name": "Café ☕ naïve — 日本語", "kind": "task", "parents": ["billing-api"], "priority": 12,
                     "status": "parked", "repos": [], "tags": ["context-unit"]})
add("unit-quoted-name", {"name": "Billing API: v2 #3", "kind": "task", "parents": [], "priority": 1, "status": "active",
                         "repos": [], "tags": ["context-unit"]})
add("unknown-keys", {"zeta": 1, "alpha": {"x": [1, 2]}, "name": "N", "extra": [None, "a b"], "when": "2026-01-01"})

SOURCES = {
    "keys-types": "1: a\nnull: c\n2.5: d\n'3': e\n",
    "comments-dropped": "# lead\nname: A   # trailing\nkind: task\n# mid\nrepos:\n  - x   # in list\n  - y\n",
    "block-lists": "name: A\nrepos:\n- a\n- b\nsessions:\n  - c\n",
    "flow-multiline": "name: A\nrepos: [a,\n  b,\n  c]\n",
    "block-scalar-literal": "name: A\nnote: |\n  line1\n  line2\n",
    "block-scalar-folded": "name: A\nnote: >\n  line1\n  line2\n\n  line3\n",
    "block-scalar-strip": "name: A\nnote: |-\n  line1\n  line2\n",
    "block-scalar-keep": "name: A\nnote: |+\n  line1\n\n",
    "double-quoted-escapes": 'name: "a\\tb\\nc\\u00e9\\x41\\\\ \\" \\0"\n',
    "single-quoted-multiline": "name: 'a\n  b\n\n  c'\n",
    "plain-multiline": "name: a\n  b\n  c\n",
    "implicit-types": "a: yes\nb: No\nc: on\nd: Off\ne: ~\nf:\ng: null\nh: 0x1f\ni: 017\nj: 1_000\nk: 1:30\nl: 1.5\nm: .inf\nn: -.inf\no: 1e3\np: 1.0e+3\n",
    "timestamps": "a: 2026-01-02\nb: 2026-1-2 3:04:05\nc: 2026-01-02T03:04:05Z\nd: 2026-01-02 03:04:05.5 +01:00\ne: 2026-01-02 03:04:05 -5\nf: 2026-01-02T03:04:05.123456789\n",
    "floats": "a: 1e-05\nb: 1.0e+16\nc: 0.5\nd: .5\ne: 3.\nf: 1_0.5\ng: 12345678901234567890.0\nh: 0.00001\ni: 100.0\n",
    "big-ints": "a: 123456789012345678901234567890\nb: -0\nc: +5\nd: 0b101\ne: 0x_ff\n",
    "dup-keys": "a: 1\nb: 2\na: 3\n",
    "empty-values": "a:\nb: ''\nc: \"\"\nd: ~\ne: []\nf: {}\n",
    "nested-flow-source": "a: {b: [1, 2], c: {d: e}}\nf: [{g: 1}, {h: [2]}]\n",
    "quoted-keys": "'a b': 1\n\"c: d\": 2\n'': 3\n'1': 4\n",
    "long-key": "k" * 130 + ": v\n",
    "tab-in-value": "a: \"x\\ty\"\n",
    "yaml-document-markers": "name: '---'\nb: '...'\nc: '--- a'\n",
    "unicode": "name: Café ☕\nb: \"日本語\"\nc: '😀'\nd: \"\\U0001F600\"\n",
    "empty": "",
    "only-comment": "# nothing\n",
    "template": "name:\nkind: customer          # customer | task\nparents: []             # zero or more\npriority: 5\nstatus: active\n# ongoing: true\nrepos: []\nsessions: []\ntags: [context-unit]\n",
}
for name, src in SOURCES.items():
    meta = yaml.safe_load(src) or {}
    cases.append({"name": "src-" + name, "source": src, "yaml": dump(meta)})

with open("golden.json", "w", encoding="utf-8") as f:
    json.dump(cases, f, ensure_ascii=False, indent=0)
    f.write("\n")
print(len(cases), "cases")
