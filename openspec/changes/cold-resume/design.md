# Design

## When the cache runs out

The clock starts at the last answer. The transcript gives it (`lastAnswer`, the time of the last
record with usage), except while the session waits on a question: Claude Code writes that answer only
once the user has replied, so there the last state change counts. Without `lastAnswer` (an older
feed) the last state change counts too. The cache lasts an hour, or 5 minutes when the session's
model wrote nothing to the 1-hour cache.

One helper computes this for the live mark and for the history, so the two cannot differ.

## After a compaction

A `compact_boundary` record carries `compactMetadata.postTokens`. That becomes the context until the
next answer. The next prompt adds the system prompt and tools to it (about 45k in practice), which
stays under the 100k limit. Without `postTokens` the context stays as it was.

## History

An entry gets an optional `cache`: `{context, lastAnswer, model, oneHour}`. The price is computed
when shown, so a changed price table applies. A newer answer alone does not cause a write: the file
is written when a session ends and every 5 minutes anyway. A session seen without stats keeps what
was known. Entries without `cache` stay valid.

## State

`recent[].cache` is `{at, context, large, cost}`, or null when unknown. `large` is decided by the
server with the limit the mark uses. The page compares `at` with its own clock, so a menu opened
later is right.

## Start fresh

It is the existing New session form, filled with the session's folders and flags. No new route. A
launch that is no preset, suggestion or unit launch asks for the confirmation on the Mac, as New
session always does. The conversation is not carried over, and the form says so.
