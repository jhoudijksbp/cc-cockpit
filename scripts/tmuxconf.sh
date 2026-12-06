# shellcheck shell=bash
# Shared by install.sh and uninstall.sh: the one marked line cc-cockpit puts in
# the user's tmux configuration. Sourced, not run. Works with macOS bash 3.2.
#
# tmux loads ~/.tmux.conf, then $XDG_CONFIG_HOME/tmux/tmux.conf, then
# ~/.config/tmux/tmux.conf, each one that exists. The line goes at the end of
# the last one: a file loaded later (a theme setting status-right) would
# otherwise undo it. run-shell (TPM) in a config file finishes before the next
# line, so the end of the file also comes after the plugins.
#
# Needs: CONFIG_DIR, STATE_DIR, HOME. Records in STATE_DIR which files it
# created and where it added a newline, so removal leaves a file as it was.

CC_LINE="source-file \"$CONFIG_DIR/tmux.conf\" # cc-cockpit"

# tmux_candidates prints the user configuration files in tmux's load order.
tmux_candidates() {
  printf '%s\n' "$HOME/.tmux.conf"
  if [ -n "${XDG_CONFIG_HOME:-}" ] && [ "$XDG_CONFIG_HOME" != "$HOME/.config" ]; then
    printf '%s\n' "$XDG_CONFIG_HOME/tmux/tmux.conf"
  fi
  printf '%s\n' "$HOME/.config/tmux/tmux.conf"
}

# tmux_target prints the file tmux loads last; ~/.tmux.conf when none exists.
tmux_target() {
  local target="$HOME/.tmux.conf" f
  while IFS= read -r f; do
    [ -f "$f" ] && target=$f
  done <<EOF
$(tmux_candidates)
EOF
  printf '%s\n' "$target"
}

_recorded() { [ -f "$STATE_DIR/$1" ] && grep -qxF "$2" "$STATE_DIR/$1"; }
_record() { mkdir -p "$STATE_DIR"; _recorded "$1" "$2" || printf '%s\n' "$2" >>"$STATE_DIR/$1"; }
_forget() {
  [ -f "$STATE_DIR/$1" ] || return 0
  grep -vxF "$2" "$STATE_DIR/$1" >"$STATE_DIR/$1.tmp" || true
  mv "$STATE_DIR/$1.tmp" "$STATE_DIR/$1"
}

# Records of an install before 2026-12-04 named only ~/.tmux.conf, in empty files.
_upgrade_records() {
  if [ -f "$STATE_DIR/added-newline" ]; then
    _record newline-added "$HOME/.tmux.conf"
    rm -f "$STATE_DIR/added-newline"
  fi
  if [ -f "$STATE_DIR/created-tmux-conf" ]; then
    _record created "$HOME/.tmux.conf"
    rm -f "$STATE_DIR/created-tmux-conf"
  fi
}

# tmux_add_line FILE: append the marked line once, after a dated backup.
tmux_add_line() {
  local file=$1 backup
  _upgrade_records
  if [ -f "$file" ] && grep -qxF "$CC_LINE" "$file"; then
    say "$file already loads cc-cockpit"
    return 0
  fi
  if [ -f "$file" ]; then
    backup="$file.cc-cockpit-backup-$(date +%Y%m%d%H%M%S)"
    cp -p "$file" "$backup"
    say "Backed up $file to $backup"
    if [ -s "$file" ] && [ -n "$(tail -c 1 "$file")" ]; then
      printf '\n' >>"$file"
      _record newline-added "$file"
    fi
  else
    mkdir -p "$(dirname "$file")"
    _record created "$file"
  fi
  printf '%s\n' "$CC_LINE" >>"$file"
  say "Added one line to the end of $file"
}

# tmux_remove_line FILE: take out the marked line, and the newline added before
# it, so the file is as it was; remove the file when cc-cockpit created it.
tmux_remove_line() {
  local file=$1 tmp
  _upgrade_records
  [ -f "$file" ] && grep -qxF "$CC_LINE" "$file" || return 0
  tmp=$(mktemp)
  grep -vxF "$CC_LINE" "$file" >"$tmp" || true
  if _recorded newline-added "$file"; then
    printf '%s' "$(cat "$tmp")" >"$tmp.2"
    mv "$tmp.2" "$tmp"
  fi
  cat "$tmp" >"$file"
  rm -f "$tmp"
  _forget newline-added "$file"
  if _recorded created "$file" && [ ! -s "$file" ]; then
    rm -f "$file"
    say "Removed $file (cc-cockpit had created it)"
  else
    say "Removed the cc-cockpit line from $file"
  fi
  _forget created "$file"
}
