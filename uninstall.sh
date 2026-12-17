#!/usr/bin/env bash
# Removes what install.sh added. Keeps your priorities unless you pass --purge.
# The backups install.sh made of your tmux config stay: they are your files.
set -euo pipefail

REPO=$(cd "$(dirname "$0")" && pwd)
CONFIG_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/cc-cockpit"
STATE_DIR="$CONFIG_DIR/install-state"
BIN="$HOME/.local/bin/cockpit"
FEED=cc-cockpit-feed
IMAGE=cc-cockpit-feed:local

purge=""
case "${1:-}" in
  --purge) purge=yes ;;
  "") ;;
  *) printf 'usage: %s [--purge]\n' "$0"; exit 2 ;;
esac

say() { printf '%s\n' "$*"; }
# shellcheck source=scripts/tmuxconf.sh
. "$REPO/scripts/tmuxconf.sh"

# Every tmux config file: take out exactly the line install.sh added, and the
# newline it added before it, so each file is as it was.
while IFS= read -r f; do
  tmux_remove_line "$f"
done <<EOF
$(tmux_candidates)
EOF

# A running tmux: take the binding and the status segment out now.
if command -v tmux >/dev/null 2>&1 && tmux info >/dev/null 2>&1; then
  tmux bind-key i display-message 2>/dev/null || true
  right=$(tmux show-options -gv status-right 2>/dev/null || true)
  tmux set-option -g status-right "${right/ \#\($BIN status\)/}" 2>/dev/null || true
fi

# The unit context hook: out of settings.docker.json, the rest of it stays.
if [ -x "$BIN" ]; then
  "$BIN" hook uninstall || say "Could not remove the unit context hook from ~/.claude/settings.docker.json (see above)."
fi
rm -f "$BIN"
if command -v docker >/dev/null 2>&1; then
  docker rm -f "$FEED" >/dev/null 2>&1 || true
  docker rmi "$IMAGE" >/dev/null 2>&1 || true
fi
rm -f "$CONFIG_DIR/tmux.conf"
rm -rf "${STATE_DIR:?}" "${REPO:?}/bin"
# What cc-cockpit keeps between runs (the alerts sent): its own, not yours.
rm -rf "${XDG_STATE_HOME:-$HOME/.local/state}/cc-cockpit"
if [ -n "$purge" ]; then
  rm -f "$CONFIG_DIR/priorities.json" "$CONFIG_DIR/names.json" "$CONFIG_DIR/config" "$CONFIG_DIR/presets"
fi
rmdir "$CONFIG_DIR" 2>/dev/null || true

say "cc-cockpit removed.${purge:+ Priorities removed too.}"
[ -n "$purge" ] || [ ! -f "$CONFIG_DIR/priorities.json" ] ||
  say "Your priorities stay in $CONFIG_DIR/priorities.json (remove them with --purge)."
