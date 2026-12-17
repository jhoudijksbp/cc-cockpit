#!/usr/bin/env bash
# Installs cc-cockpit on this Mac. Safe to run again; ./uninstall.sh undoes it.
#
# What it changes, and nothing else:
#   ~/.local/bin/cockpit                 the binary (built in Docker, no Go needed)
#   ~/.config/cc-cockpit/tmux.conf       key binding and status bar (cc-cockpit's own file)
#   your tmux config                     one marked line at the end that sources that file
#                                        (backup first): ~/.config/tmux/tmux.conf when you
#                                        have one, else ~/.tmux.conf
#   Docker: image cc-cockpit-feed:local and container cc-cockpit-feed (read-only)
#   ~/.claude/settings.docker.json       when it exists: one SessionStart hook that gives each
#                                        session its context unit (backup first); never created
set -euo pipefail

REPO=$(cd "$(dirname "$0")" && pwd)
CONFIG_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/cc-cockpit"
STATE_DIR="$CONFIG_DIR/install-state"
BIN_DIR="$HOME/.local/bin"
BIN="$BIN_DIR/cockpit"
FEED=cc-cockpit-feed
IMAGE=cc-cockpit-feed:local
VOLUME=claude-code-home
PORT=47231

say() { printf '%s\n' "$*"; }
# shellcheck source=scripts/tmuxconf.sh
. "$REPO/scripts/tmuxconf.sh"

# --- 1. Prerequisites: check everything before changing anything ------------
missing=()
[ "$(uname -s)" = Darwin ] || missing+=("macOS: this is $(uname -s); cc-cockpit runs on the Mac host")
if ! command -v tmux >/dev/null 2>&1; then
  missing+=("tmux: brew install tmux")
else
  v=$(tmux -V | sed 's/[^0-9.]//g')
  major=${v%%.*}
  minor=${v#*.}
  minor=${minor%%.*}
  if [ "${major:-0}" -lt 3 ] || { [ "$major" -eq 3 ] && [ "${minor:-0}" -lt 2 ]; }; then
    missing+=("tmux 3.2 or newer (popups): brew upgrade tmux (now $(tmux -V))")
  fi
fi
if ! command -v docker >/dev/null 2>&1; then
  missing+=("Docker: install Docker Desktop, or: brew install colima docker docker-buildx")
elif ! docker info >/dev/null 2>&1; then
  missing+=("Docker running: start Docker Desktop (or: colima start)")
elif ! docker buildx version >/dev/null 2>&1; then
  missing+=("docker buildx (BuildKit): brew install docker-buildx; see claude-docker's docs/installation.md, 'BuildKit on Colima'")
fi
command -v claude-docker >/dev/null 2>&1 ||
  missing+=("claude-docker on your PATH: see https://github.com/schubergphilis/claude-docker#quickstart")
command -v curl >/dev/null 2>&1 || missing+=("curl")

if [ ${#missing[@]} -gt 0 ]; then
  say "cc-cockpit: nothing was changed. Missing:"
  for m in "${missing[@]}"; do say "  - $m"; done
  exit 1
fi

if [ -f "$CONFIG_DIR/config" ]; then
  url=$(sed -n 's/^[[:space:]]*feed_url[[:space:]]*=[[:space:]]*//p' "$CONFIG_DIR/config" | tail -n 1)
  case "$url" in http://127.0.0.1:*) PORT=${url##*:} ;; esac
fi

# --- 2. Build in Docker -------------------------------------------------------
version=$(git -C "$REPO" describe --always --dirty 2>/dev/null || echo dev)
say "Building cc-cockpit $version in Docker (first time: a minute or two)..."
docker build --quiet --build-arg "VERSION=$version" --target bin --output "type=local,dest=$REPO/bin" "$REPO" >/dev/null
docker build --quiet --build-arg "VERSION=$version" --target feed -t "$IMAGE" "$REPO" >/dev/null

case "$(uname -m)" in
  arm64) arch=arm64 ;;
  x86_64) arch=amd64 ;;
  *) say "cc-cockpit: unsupported CPU $(uname -m)"; exit 1 ;;
esac
mkdir -p "$BIN_DIR"
cp "$REPO/bin/cockpit-darwin-$arch" "$BIN.new"
chmod 755 "$BIN.new"
mv "$BIN.new" "$BIN"
say "Installed $BIN"

# --- 3. The feed container ----------------------------------------------------
# Read-only, no capabilities, as the owner of Claude's sessions directory (it is
# private to its owner: root when claude-docker runs Claude as root), --pid/
# --cgroupns=host to tell live sessions from ended ones, served on localhost only.
# Before the first session there is no directory yet: then the user's own UID.
owner=$(docker run --rm --read-only --cap-drop ALL --network none -v "$VOLUME:/h:ro" \
  "$IMAGE" --dir /h/sessions --print-owner 2>/dev/null) || owner="$(id -u):$(id -g)"
docker rm -f "$FEED" >/dev/null 2>&1 || true
docker run -d --name "$FEED" --restart unless-stopped \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  --pid=host --cgroupns=host --user "$owner" \
  -v "$VOLUME:/h:ro" -p "127.0.0.1:$PORT:8080" \
  "$IMAGE" --dir /h/sessions >/dev/null
say "Started the feed container $FEED on 127.0.0.1:$PORT"

# --- 4. tmux ------------------------------------------------------------------
mkdir -p "$CONFIG_DIR" "$STATE_DIR"
cat >"$CONFIG_DIR/tmux.conf" <<EOF
# cc-cockpit: written by install.sh, removed by uninstall.sh. Change the repository, not this file.
set -g status-interval 5
if -F '#{m:*cockpit status*,#{status-right}}' '' 'set -ga status-right " #($BIN status)"'
if -F '#{<:#{status-right-length},80}' 'set -g status-right-length 80' ''
bind-key i run-shell "$BIN window"
# Pass Claude Code's links (OSC 8) on to the terminal, so they can be clicked
# (tmux 3.4 and newer; older ones ignore it). Takes effect for a new client.
set -as terminal-features ',*:hyperlinks'
EOF

# Presets for `n` in the inbox: the user's own file, never overwritten.
if [ ! -e "$CONFIG_DIR/presets" ]; then
  cat >"$CONFIG_DIR/presets" <<'EOF'
# cc-cockpit presets: what `n` in the inbox can start, one per line:
#   name   folder   [claude-docker options...]
# For example (remove the # to use a line):
# shop     ~/Projects/webshop      --gh
# cockpit  ~/Projects/cc-cockpit
#
# Optional: a variable set for claude-docker at every start, for all presets
# (env *) or one (env name, which wins over * for the same variable):
# env *     GH_TOKEN=$(my-token-tool personal)
# env shop  GH_TOKEN=$(my-token-tool work)
EOF
  say "Wrote an example $CONFIG_DIR/presets: add your own repositories there"
fi

# The line goes at the end of the tmux configuration file loaded last, and
# out of any other one (an earlier install put it in ~/.tmux.conf).
target=$(tmux_target)
while IFS= read -r f; do
  [ "$f" = "$target" ] || tmux_remove_line "$f"
done <<EOF
$(tmux_candidates)
EOF
tmux_add_line "$target"

# A running tmux: load cc-cockpit's own file only, not the user's whole config.
if tmux info >/dev/null 2>&1; then
  tmux source-file "$CONFIG_DIR/tmux.conf" && say "Loaded cc-cockpit into the running tmux"
fi

# --- 5. Check -----------------------------------------------------------------
ok=""
for _ in 1 2 3 4 5 6 7 8 9 10; do
  if curl -sf --max-time 1 "http://127.0.0.1:$PORT/sessions" >/dev/null; then ok=yes; break; fi
  sleep 0.5
done
if [ -n "$ok" ]; then
  say "The feed answers."
else
  say "The feed does not answer yet: docker logs $FEED"
fi
case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *) say "Note: $BIN_DIR is not on your PATH; add it to use 'cockpit' in a shell (tmux uses the full path)." ;;
esac
if ! command -v terminal-notifier >/dev/null 2>&1 && [ ! -x /opt/homebrew/bin/terminal-notifier ] && [ ! -x /usr/local/bin/terminal-notifier ]; then
  say "Tip: brew install terminal-notifier, so a click on a P1 notification takes you to the session."
fi
# claude-docker uses settings.docker.json only when it exists; without it the
# settings in the shared volume apply, which install.sh does not touch.
# The unit context hook: in settings.docker.json when it exists, else a tip.
if [ -f "$HOME/.claude/settings.docker.json" ]; then
  "$BIN" hook install || say "Could not add the unit context hook to ~/.claude/settings.docker.json (see above)."
else
  say "Tip: to give Claude sessions in containers the context of their context unit, add the hook below to"
  say "the settings Claude uses there (or create ~/.claude/settings.docker.json and run install.sh again):"
  "$BIN" hook print || true
fi
if [ -f "$HOME/.claude/settings.docker.json" ] && ! grep -qs FORCE_HYPERLINK "$HOME/.claude/settings.docker.json"; then
  say "Tip: for clickable links in Claude Code, add to ~/.claude/settings.docker.json:  \"env\": {\"FORCE_HYPERLINK\": \"1\"}"
fi
say ""
say "Done. In tmux: prefix i takes you to the inbox window; n there starts a task from your presets."
say "Undo everything: $REPO/uninstall.sh"
