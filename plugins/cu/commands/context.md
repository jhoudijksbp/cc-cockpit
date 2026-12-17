---
description: "Context unit: load this session's context unit from the cockpit (instructions, references, its task and the task's document)"
---

Load the context of the **context unit** this session works in, from `cockpit web` on the Mac, and use it for the rest of the session. A context unit is the user's grouping of one piece of work: its instructions, references, tasks and what is known about each task.

## Fetch

`cockpit web` listens on the Mac. Inside a claude-docker container it is `host.docker.internal`; on the Mac itself `127.0.0.1`. Try `$CC_COCKPIT_URL` when it is set, then port 47233 (the default), then 47232, on `host.docker.internal` and then on `127.0.0.1`, and stop at the first that answers. Never send an `Origin` header (the cockpit refuses it). The session ID is `$CLAUDE_CODE_SESSION_ID`.

```sh
for H in ${CC_COCKPIT_URL:+"$CC_COCKPIT_URL"} http://host.docker.internal:47233 http://host.docker.internal:47232 http://127.0.0.1:47233 http://127.0.0.1:47232; do
  out=$(curl -fsS --max-time 3 -G "$H/session/context" --data-urlencode "id=$CLAUDE_CODE_SESSION_ID" --data-urlencode "cwd=$PWD") && { echo "$H"; echo "$out"; break; }
done
```

The answer is JSON: `{ok, unit, slug, instructions, references: {links, text}, task, note}`. `task` (or null) is the open task this session was started for, with `document`: the text of its task document.

## Then

- **Nothing answered:** say in one line that the cockpit is not reachable (is `cockpit web` running on the Mac?) and stop.
- **`ok: false`:** quote its `reason` in one line and stop.
- **`unit: null`:** quote the `note` in one line (the session is in no context unit, or its repo is in several) and stop.
- **Otherwise:** take the instructions, references, task and task document as context from the user for this session, and follow the instructions. Do not repeat them back. Answer in one line which unit (and task) this session works in, and how many references and whether there is a task document.

Later in the session, when something worth keeping about this task comes up, offer to append it to the task's document (`POST <host>/session/docs/append` with JSON `{"id": "<session id>", "text": "..."}`, built with `jq`); only after the user agrees.
