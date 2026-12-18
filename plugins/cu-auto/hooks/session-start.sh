#!/bin/sh
# SessionStart hook: print this session's context unit (plain text) from
# cockpit web. Silent and exit 0 when there is no unit or no cockpit.

input=$(cat 2>/dev/null)
id=$(printf '%s' "$input" | sed -n 's/.*"session_id"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)
[ -n "$id" ] || id=${CLAUDE_CODE_SESSION_ID:-}
[ -n "$id" ] || exit 0

for h in ${CC_COCKPIT_URL:+"$CC_COCKPIT_URL"} http://host.docker.internal:47232 http://127.0.0.1:47232; do
  out=$(curl -fsS --connect-timeout 1 --max-time 2 -G "$h/session/context" \
    --data-urlencode "id=$id" \
    --data-urlencode "cwd=${CLAUDE_PROJECT_DIR:-$PWD}" \
    --data-urlencode "format=text" 2>/dev/null) || continue
  if [ -n "$out" ]; then
    printf '%s\n\n' "$out"
    echo "Run /cu:context for the rules of this context unit and the start check."
    break
  fi
done
exit 0
