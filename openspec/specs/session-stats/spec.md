# session-stats Specification

## Purpose
Shows per live session what it is about and how heavy it is (title, branch, model, effort,
context, estimated cost), so the user can tell sessions apart and spot one that is running full
or costing a lot.

## Requirements

### Requirement: Stats per session
The feed SHALL report for each live session, from its transcript: the model of its last
answer, the effort, the git branch, Claude's short title of the session, the name the user gave
it with `/name` (the last one), the context in use (the input tokens of its last answer, cached
ones included), and its tokens per model (input, output, cache read, cache write).

#### Scenario: A session with answers
- **GIVEN** a live session whose last answer came from `claude-opus-5-5` with 461k cached input tokens
- **WHEN** the feed reports it
- **THEN** it carries the model `claude-opus-5-5` and a context of about 461k tokens

#### Scenario: A session without a transcript yet
- **WHEN** a session has no transcript yet
- **THEN** it is reported as before, without stats

#### Scenario: A session named with /name
- **GIVEN** a session whose transcript holds two `custom-title` records, "Gatekeeper" and then "Gatekeeper 2"
- **WHEN** the feed reports it
- **THEN** its stats carry the custom title "Gatekeeper 2", next to Claude's own title

### Requirement: Answers counted once
The feed SHALL count the tokens of each answer once, even when the transcript holds several
records of that answer.

#### Scenario: A streamed answer
- **GIVEN** three transcript records of one answer (the same message ID)
- **WHEN** the feed adds up the tokens
- **THEN** that answer counts once, with its last record

### Requirement: Two lines per session
Each inbox row SHALL have a second, subdued line with the title, the branch, the short model
name, the effort, the context, and the estimated cost.

#### Scenario: Row with stats
- **GIVEN** a session with title "Add the inbox", branch `add-hub`, model `claude-opus-5-5`, effort high, context 463k and $8.93
- **WHEN** the inbox shows it
- **THEN** its second line shows "Add the inbox", `add-hub`, `opus-5.5 high`, `463k` and `$8.93`

### Requirement: Cost estimate
The inbox SHALL estimate a session's cost from its tokens per model and a price table at list
rates, show it marked as an estimate, show the total of the live sessions in the header, and
show no amount for a model the table does not know.

#### Scenario: Known model
- **GIVEN** 1M cache-read tokens of `claude-opus-5-5` at $0.20 per million
- **WHEN** the inbox estimates the cost
- **THEN** it shows $0.20

#### Scenario: Unknown model
- **WHEN** a session used a model that is not in the price table
- **THEN** its cost shows as "?" and the header total says it is incomplete

#### Scenario: Own prices
- **GIVEN** a line for a model in `~/.config/cc-cockpit/prices`
- **WHEN** the inbox estimates the cost
- **THEN** that price is used instead of the built-in one
