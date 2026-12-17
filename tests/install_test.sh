#!/usr/bin/env bash
# Tests install.sh and uninstall.sh on a temporary HOME with stand-ins for
# uname, tmux, docker, claude-docker and curl. Nothing on this machine changes.
#   bash tests/install_test.sh
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
fails=0

pass() { printf 'ok   %s\n' "$1"; }
fail() { printf 'FAIL %s\n' "$1"; fails=$((fails + 1)); }
check() { if eval "$2"; then pass "$1"; else fail "$1"; fi; }

# A copy of the repository: install.sh builds into <repo>/bin.
repo="$WORK/repo"
mkdir -p "$repo"
cp "$ROOT/install.sh" "$ROOT/uninstall.sh" "$repo/"
mkdir -p "$repo/scripts"
cp "$ROOT/scripts/tmuxconf.sh" "$repo/scripts/"

# Stand-ins. LOG records the docker and tmux calls.
stubs="$WORK/stubs"
mkdir -p "$stubs"
LOG="$WORK/calls.log"
export LOG
cat >"$stubs/uname" <<'EOF'
#!/bin/sh
case "$1" in -m) echo arm64 ;; *) echo Darwin ;; esac
EOF
cat >"$stubs/tmux" <<'EOF'
#!/bin/sh
echo "tmux $*" >>"$LOG"
case "$1" in -V) echo "tmux 3.5a" ;; info) [ -f "$LOG.running" ] || exit 1 ;; show-options) echo "x #(cockpit status)" ;; esac
exit 0
EOF
cat >"$stubs/docker" <<'EOF'
#!/bin/sh
echo "docker $*" >>"$LOG"
if [ "$1" = build ]; then
  for a in "$@"; do
    case "$a" in type=local,dest=*)
      d=${a#type=local,dest=}; mkdir -p "$d"
      printf '#!/bin/sh\necho "cockpit $*" >>"$LOG"\necho cockpit\n' >"$d/cockpit-darwin-arm64"
      cp "$d/cockpit-darwin-arm64" "$d/cockpit-darwin-amd64" ;;
    esac
  done
fi
exit 0
EOF
printf '#!/bin/sh\nexit 0\n' >"$stubs/claude-docker"
printf '#!/bin/sh\nexit 0\n' >"$stubs/curl"
chmod +x "$stubs"/*

# Only the basic tools the scripts use, so a real tmux or docker on this
# machine can never be found or touched.
tools="$WORK/tools"
mkdir -p "$tools"
for t in bash sh env cat cp mv rm mkdir rmdir chmod touch date tail sed grep mktemp id dirname sleep printf ls head cmp; do
  p=$(command -v "$t" 2>/dev/null) && [ "${p#/}" != "$p" ] && ln -s "$p" "$tools/$t"
done

# Run a script with a fresh environment: the stand-ins, then the basic tools.
run() { # home script [args]
  local home=$1 script=$2
  shift 2
  env -i HOME="$home" PATH="$stubs:$tools" LOG="$LOG" bash "$repo/$script" "$@"
}

# --- Prerequisite missing: nothing changes ---------------------------------
home="$WORK/home-missing"
mkdir -p "$home"
mv "$stubs/tmux" "$WORK/tmux.off"
set +e
# shellcheck disable=SC2034 # used in the check strings below
out=$(run "$home" install.sh 2>&1)
code=$?
set -e
mv "$WORK/tmux.off" "$stubs/tmux"
check "missing tmux: install stops" "[ $code -ne 0 ]"
check "missing tmux: names brew install tmux" "printf '%s' \"\$out\" | grep -q 'brew install tmux'"
check "missing tmux: HOME untouched" "[ -z \"\$(ls -A '$home')\" ]"

# --- Existing ~/.tmux.conf, without a trailing newline ---------------------
home="$WORK/home-existing"
mkdir -p "$home"
printf 'set -g mouse on\nset -g base-index 1' >"$home/.tmux.conf"
cp "$home/.tmux.conf" "$WORK/original.conf"

run "$home" install.sh >/dev/null
run "$home" install.sh >/dev/null
line="source-file \"$home/.config/cc-cockpit/tmux.conf\" # cc-cockpit"
check "install: binary installed" "[ -x '$home/.local/bin/cockpit' ]"
check "install: prefix i goes to the home window" "grep -qx 'bind-key i run-shell \"$home/.local/bin/cockpit window\"' '$home/.config/cc-cockpit/tmux.conf'"
check "install: example presets written" "grep -q '^# shop ' '$home/.config/cc-cockpit/presets'"
check "install twice: marked line once" "[ \$(grep -cxF '$line' '$home/.tmux.conf') -eq 1 ]"
check "install: user's lines kept" "grep -qx 'set -g mouse on' '$home/.tmux.conf' && grep -qx 'set -g base-index 1' '$home/.tmux.conf'"
check "install twice: one backup" "[ \$(ls '$home' | grep -c '^.tmux.conf.cc-cockpit-backup-') -eq 1 ] || [ \$(ls -a '$home' | grep -c '^.tmux.conf.cc-cockpit-backup-') -eq 1 ]"
check "install: backup equals the original" "cmp -s '$WORK/original.conf' \"\$(ls -d '$home'/.tmux.conf.cc-cockpit-backup-* | head -n 1)\""
check "install: no settings.docker.json: the hook is printed, not installed" "grep -q 'cockpit hook print' '$LOG' && ! grep -q 'cockpit hook install' '$LOG' && [ ! -e '$home/.claude/settings.docker.json' ]"
check "install: feed started read-only on localhost" "grep -q 'docker run -d --name cc-cockpit-feed .*--read-only.*--pid=host.*-v claude-code-home:/h:ro -p 127.0.0.1:47231:8080' '$LOG'"

printf '{"abc": 1}\n' >"$home/.config/cc-cockpit/priorities.json"
run "$home" uninstall.sh >/dev/null
check "uninstall: ~/.tmux.conf byte-identical to before" "cmp -s '$WORK/original.conf' '$home/.tmux.conf'"
check "uninstall: binary gone" "[ ! -e '$home/.local/bin/cockpit' ]"
check "uninstall: own tmux file gone" "[ ! -e '$home/.config/cc-cockpit/tmux.conf' ]"
check "uninstall: feed container and image removed" "grep -q 'docker rm -f cc-cockpit-feed' '$LOG' && grep -q 'docker rmi cc-cockpit-feed:local' '$LOG'"
check "uninstall: priorities kept" "[ -f '$home/.config/cc-cockpit/priorities.json' ]"
check "uninstall: presets kept" "[ -f '$home/.config/cc-cockpit/presets' ]"
check "uninstall: the hook is taken out" "grep -q 'cockpit hook uninstall' '$LOG'"
run "$home" uninstall.sh --purge >/dev/null
check "uninstall --purge: priorities removed" "[ ! -e '$home/.config/cc-cockpit' ]"

# --- No ~/.tmux.conf before ------------------------------------------------
home="$WORK/home-fresh"
mkdir -p "$home/.claude"
printf '{}\n' >"$home/.claude/settings.docker.json"
: >"$LOG"
# shellcheck disable=SC2034 # used in the check string below
fresh_out=$(run "$home" install.sh)
check "fresh: settings.docker.json exists: the hook is installed" "grep -q 'cockpit hook install' '$LOG'"
check "fresh: tip to install terminal-notifier" "printf '%s' \"\$fresh_out\" | grep -q 'brew install terminal-notifier'"
check "fresh: ~/.tmux.conf created with the line only" "[ \"\$(cat '$home/.tmux.conf')\" = '$(printf '%s' "source-file \"$home/.config/cc-cockpit/tmux.conf\" # cc-cockpit")' ]"
mkdir -p "$home/.local/state/cc-cockpit"
printf '{}' >"$home/.local/state/cc-cockpit/alerted.json" # as cockpit status leaves it
run "$home" uninstall.sh >/dev/null
check "fresh: uninstall removes the ~/.tmux.conf it created" "[ ! -e '$home/.tmux.conf' ]"
check "fresh: uninstall removes the alert state" "[ ! -e '$home/.local/state/cc-cockpit' ]"

# --- A theme in ~/.config/tmux/tmux.conf, and an earlier install ------------
# As found on 2026-12-04: tmux loads ~/.tmux.conf, then ~/.config/tmux/tmux.conf,
# whose status-right undid the line in ~/.tmux.conf.
home="$WORK/home-xdg"
mkdir -p "$home/.config/tmux"
printf 'set -g mouse on\n' >"$home/.tmux.conf"
cp "$home/.tmux.conf" "$WORK/xdg-original-tmux.conf"
printf 'set -g status-right "%%H:%%M"\nset -g @plugin tmux-plugins/tpm\nrun %s\n' \
  "'~/.config/tmux/plugins/tpm/tpm'" >"$home/.config/tmux/tmux.conf"
cp "$home/.config/tmux/tmux.conf" "$WORK/xdg-original-theme.conf"
line="source-file \"$home/.config/cc-cockpit/tmux.conf\" # cc-cockpit"
printf '%s\n' "$line" >>"$home/.tmux.conf" # the earlier install's line

mkdir -p "$home/.config/cc-cockpit"
printf 'mine  /work/mine  --gh\n' >"$home/.config/cc-cockpit/presets" # the user's own presets
touch "$LOG.running" # tmux is running in this scenario
run "$home" install.sh >/dev/null
run "$home" install.sh >/dev/null
check "xdg: line moved out of ~/.tmux.conf, which is as it was" "cmp -s '$WORK/xdg-original-tmux.conf' '$home/.tmux.conf'"
check "xdg: line once in ~/.config/tmux/tmux.conf" "[ \$(grep -cxF '$line' '$home/.config/tmux/tmux.conf') -eq 1 ]"
check "xdg: line is the last one, after the plugins" "[ \"\$(tail -n 1 '$home/.config/tmux/tmux.conf')\" = '$line' ]"
check "xdg: the user's presets are not overwritten" "[ \"\$(cat '$home/.config/cc-cockpit/presets')\" = 'mine  /work/mine  --gh' ]"
check "xdg: the theme file was backed up" "ls '$home/.config/tmux/' | grep -q '^tmux.conf.cc-cockpit-backup-'"
check "xdg: running tmux loads only cc-cockpit's own file" "grep -q 'tmux source-file $home/.config/cc-cockpit/tmux.conf' '$LOG'"

run "$home" uninstall.sh >/dev/null
check "xdg: uninstall leaves the theme file byte-identical" "cmp -s '$WORK/xdg-original-theme.conf' '$home/.config/tmux/tmux.conf'"
check "xdg: uninstall leaves ~/.tmux.conf as it was" "cmp -s '$WORK/xdg-original-tmux.conf' '$home/.tmux.conf'"
check "xdg: uninstall puts tmux's prefix i back in the running tmux" "grep -q 'tmux bind-key i display-message' '$LOG'"
rm -f "$LOG.running"

echo
if [ "$fails" -gt 0 ]; then
  echo "$fails failed"
  exit 1
fi
echo "all passed"
