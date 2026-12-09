# Tasks

## 1. Turn state from the transcript (session-feed)

- [x] 1.1 An answer with `stop_reason` `end_turn` ends the turn; a question to the user still
  waits; a sub-agent's answer does not end the main turn. Verify: transcript test over a
  sequence of records, including a streamed answer and an answer without `turn_duration`.
- [x] 1.2 The compact summary (`isCompactSummary` or `isVisibleInTranscriptOnly`) starts no turn.
  Verify: transcript test around a `/compact`, and that a real prompt afterwards still does.
- [x] 1.3 `preferNewerTranscript`: a `busy` state file is overruled by a transcript whose turn
  changed later; `waiting` and `idle` files always win. Verify: feed test with a stale busy file,
  an idle file, and a waiting file older than a busy or ended transcript.

## 2. Title from `/name` (session-stats)

- [x] 2.1 Serve the last `custom-title` record as `stats.customTitle`. Verify: transcript test
  that the last non-empty one wins and that an unset one is not served.

## 3. README

- [x] 3.1 Describe `customTitle` and idle detection from transcripts. Verify: the text matches
  the specs.
