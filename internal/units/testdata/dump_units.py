"""Prints {slug: text} as JSON: what the Python cockpit helper writes for each unit file in a
folder when it loads and dumps it unchanged (read_unit, drop_temporary_sessions, dump_unit).
Run:  uv run --no-project --with pyyaml python -I dump_units.py <folder>
"""
import json
import re
import sys
from pathlib import Path

import yaml

FM_COMMENT = "# Written by the cockpit helper; edit the body below, not this block.\n"
FM_RE = re.compile(r"^---\n(.*?)\n---\n?(.*)$", re.S)
SLUG_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9_-]*$")


def temporary(sid):
    return str(sid).startswith(("pid:", "tty:"))


out = {}
for path in sorted(Path(sys.argv[1]).glob("*.md")):
    if not SLUG_RE.match(path.stem) or path.stem in ("ambiguous", "index"):
        continue
    m = FM_RE.match(path.read_text(encoding="utf-8"))
    if not m:
        continue
    try:
        meta = yaml.safe_load(m.group(1)) or {}
    except yaml.YAMLError:
        continue
    if not isinstance(meta, dict) or not meta.get("name"):
        continue
    if isinstance(meta.get("sessions"), list):
        meta["sessions"] = [s for s in meta["sessions"] if not temporary(s)]
    fm = yaml.safe_dump(meta, sort_keys=False, allow_unicode=True, default_flow_style=None, width=100000)
    out[path.stem] = f"---\n{FM_COMMENT}{fm}---\n{m.group(2)}"
print(json.dumps(out))
