#!/bin/sh
# cc-cockpit probe: checks, read-only, whether this Mac's Docker supports the two links the
# cockpit relies on (design D3 and D4). Changes nothing; prints no tokens or environment.
#   D3: session file -> live process -> container   (a throwaway read-only container)
#   D4: tmux pane    -> `docker run` -> container   (tmux, ps and docker on the Mac)
# Run on the Mac with at least two claude-docker sessions open in tmux panes:
#   sh scripts/probe.sh
set -u

volume=claude-code-home

echo "== Docker"
docker version --format 'client {{.Client.Version}}, server {{.Server.Version}} ({{.Server.Os}}/{{.Server.Arch}})' || exit 1
echo "context: $(docker context show 2>/dev/null)"
containers=$(docker ps -q --no-trunc --filter "volume=$volume")
echo "claude-docker containers running: $(echo "$containers" | grep -c .)"
image=$(docker ps --filter "volume=$volume" --format '{{.Image}}' | head -n 1)
if [ -z "$image" ]; then
  echo "No running claude-docker session found. Start at least one, then run this again."
  exit 1
fi

echo
echo "== D3: session file -> live process -> container (image $image, read-only)"
docker run --rm --entrypoint sh \
  --pid=host --cgroupns=host --read-only --cap-drop ALL --security-opt no-new-privileges \
  --user "$(id -u):$(id -g)" -v "$volume:/h:ro" "$image" -c '
    echo "processes visible: $(ls -d /proc/[0-9]* | wc -l), own pid: $$"
    cd /h/sessions 2>/dev/null || { echo "cannot read /h/sessions"; exit 0; }
    for f in *.json; do
      [ -e "$f" ] || continue
      pid=$(jq -r .pid "$f"); start=$(jq -r .procStart "$f")
      name=$(jq -r .name "$f"); status=$(jq -r .status "$f")
      hit=""
      for d in /proc/[0-9]*; do
        s=$(sed "s/.*) //" "$d/stat" 2>/dev/null | cut -d " " -f 20)
        [ "$s" = "$start" ] || continue
        ns=$(awk "/^NSpid/ {print \$NF}" "$d/status" 2>/dev/null)
        [ "$ns" = "$pid" ] || continue
        hit=$(grep -o "[0-9a-f]\{64\}" "$d/cgroup" | tail -n 1)
        echo "$name ($status): LIVE, container ${hit:-<no id in cgroup: $(cat "$d/cgroup")>}" | cut -c1-140
        hit=yes; break
      done
      [ -n "$hit" ] || echo "$name ($status): not live (stale file $f)"
    done'

echo
echo "== D4: tmux pane -> docker run -> container"
if ! tmux list-panes -a >/dev/null 2>&1; then
  echo "tmux is not running (or not installed): start the sessions in tmux panes first."
else
  echo "now: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  tmux list-panes -a -F '#{pane_id} #{pane_tty} #{session_name}:#{window_index}.#{pane_index}' |
    while read -r pane tty target; do
      # shellcheck disable=SC2009 # pgrep cannot print the elapsed time
      run=$(ps -o etime=,command= -t "${tty#/dev/}" | grep -E '(docker|podman) run .*-it' | head -n 1 | cut -c1-60)
      echo "pane $pane $target $tty: ${run:-no docker run}"
    done
  echo "containers (created, UTC):"
  for c in $containers; do
    docker inspect -f '{{.Id}} {{.Created}}' "$c" | awk '{ print "  " substr($1, 1, 12) "  " $2 }'
  done
fi
