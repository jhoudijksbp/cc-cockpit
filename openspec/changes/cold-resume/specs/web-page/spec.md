# Spec Delta

## MODIFIED Requirements

### Requirement: Cold cache mark
The page SHALL mark a session that is waiting or your turn and has a context of 100k tokens or more
with the state of its prompt cache. In the last 20 minutes of the cache the mark SHALL count down;
once it expired, the mark SHALL show the estimated price of loading the context again, or no price
when the model's price is unknown. Before those 20 minutes, and for other sessions, there SHALL be
no mark.

#### Scenario: Cache about to run out
- **GIVEN** a session with 355k tokens of context that has been your turn for 50 minutes
- **WHEN** the page shows it
- **THEN** its row says "cold in 10m"

#### Scenario: Cache ran out
- **GIVEN** the same session on Opus 5.6, 61 minutes after its last answer
- **WHEN** the page shows it
- **THEN** its row says "cold ≈$2.84"

#### Scenario: Small or working session
- **GIVEN** a session with 40k tokens of context that has been your turn for two hours, and a busy
  session with 300k
- **WHEN** the page shows them
- **THEN** neither has a mark

#### Scenario: Resumed without a prompt
- **GIVEN** a session with 355k tokens of context, last answered three hours ago and resumed a
  minute ago
- **WHEN** the page shows it
- **THEN** its row says it is cold

## ADDED Requirements

### Requirement: When the cache expires
The prompt cache SHALL count as expired one hour after the session's last answer, or five minutes
when the session's model wrote nothing to the 1-hour cache. For a waiting session, and when the time
of the last answer is unknown, the last state change SHALL count instead of the last answer. An API
error SHALL NOT count as an answer.

#### Scenario: A question left open
- **GIVEN** a session that has waited on a question for 50 minutes
- **THEN** its cache expires in 10 minutes

### Requirement: Resume cost before the click
Where the page offers ended sessions to resume, it SHALL say what is known of their prompt cache,
counted from the last answer and not from the end of the session: the time left while it is warm;
the context size and the estimated price once it expired. Expired sessions of 100k tokens or more
SHALL be dimmed and SHALL come after the others, each part newest first. A session whose cache state
is unknown SHALL show only when it ended. No session SHALL be blocked from being resumed.

#### Scenario: Still warm
- **GIVEN** an ended session of 355k tokens whose last answer was 35 minutes ago
- **WHEN** the user opens "Resume a session…"
- **THEN** its entry says the cache is warm for 25 more minutes, and it is not dimmed

#### Scenario: Left open, then closed
- **GIVEN** a session of 355k tokens on Opus 5.6 that ended two minutes ago, its last answer ten hours ago
- **WHEN** the user opens "Resume a session…"
- **THEN** its entry shows `355k ctx` and `≈$2.84`, is dimmed and stands after the warm and small ones

#### Scenario: Cold but small
- **GIVEN** an ended session of 30k tokens, last answered yesterday
- **THEN** its entry is not dimmed

#### Scenario: Remembered before this change
- **GIVEN** a history entry without cache data
- **THEN** the session is listed and can be resumed as before

### Requirement: Start fresh
For a session of 100k tokens or more whose cache expired, the Resume form SHALL have "Start fresh"
as its main button and resuming as the second one, with its estimated price. The page SHALL offer
Start fresh for a live session with an expired mark too. Start fresh SHALL open the New session form
with the session's unit, its open task, its folders and its flags, and SHALL start nothing by itself.
It SHALL leave the old session as it is.

#### Scenario: From the Resume form
- **GIVEN** the Resume form of a cold session of 355k tokens on Opus 5.6, for an open task
- **WHEN** the user picks Start fresh
- **THEN** the New session form opens for that unit and task, with the folders and flags of the session

#### Scenario: Resume anyway
- **GIVEN** the same form
- **WHEN** the user picks "Resume anyway (≈$2.84)"
- **THEN** the session is resumed as before

#### Scenario: Warm or small
- **GIVEN** the Resume form of a warm session, or of one under 100k tokens
- **THEN** Resume is its main button and there is no Start fresh
