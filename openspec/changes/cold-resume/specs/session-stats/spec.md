# Spec Delta

## MODIFIED Requirements

### Requirement: Stats per session
The feed SHALL report for each live session, from its transcript: the model of its last
answer, the time of that answer, the effort, the git branch, Claude's short title of the session,
the name the user gave it with `/name` (the last one), the context in use (the input tokens of its
last answer, cached ones included), and its tokens per model (input, output, cache read, cache
write). After a compaction that says how many tokens it left, that number SHALL be the context
until the next answer.

#### Scenario: A session with answers
- **GIVEN** a live session whose last answer came from `claude-opus-5-5` with 461k cached input tokens
- **WHEN** the feed reports it
- **THEN** it carries the model `claude-opus-5-5`, the time of that answer and a context of about
  461k tokens

#### Scenario: A session without a transcript yet
- **WHEN** a session has no transcript yet
- **THEN** it is reported as before, without stats

#### Scenario: A session named with /name
- **GIVEN** a session whose transcript holds two `custom-title` records, "Gatekeeper" and then "Gatekeeper 2"
- **WHEN** the feed reports it
- **THEN** its stats carry the custom title "Gatekeeper 2", next to Claude's own title

#### Scenario: Compacted, no answer yet
- **GIVEN** a session whose last answer had 355k tokens of context, then a compaction that left 20k
- **WHEN** the feed reports it
- **THEN** its context is 20k
